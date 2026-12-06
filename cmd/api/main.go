// PAM API — Go service.
//
// One modular service: net/http + database/sql + remote libSQL. It replaces the Node backend for
// the v0.4 target; the Node tree remains the behavioural reference until parity is accepted.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/pam/recap/backend-go/internal/auth"
	"github.com/pam/recap/backend-go/internal/categoryllm"
	"github.com/pam/recap/backend-go/internal/config"
	"github.com/pam/recap/backend-go/internal/gmail"
	"github.com/pam/recap/backend-go/internal/httpapi"
	"github.com/pam/recap/backend-go/internal/llm"
	"github.com/pam/recap/backend-go/internal/push"
	"github.com/pam/recap/backend-go/internal/store"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	level := slog.LevelInfo
	if raw := os.Getenv("LOG_LEVEL"); raw == "debug" {
		level = slog.LevelDebug
	}
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: level}))
	slog.SetDefault(logger)

	cfg, err := config.Load(nil)
	if err != nil {
		return fmt.Errorf("configuration: %w", err)
	}
	for _, warning := range cfg.Warnings {
		logger.Warn("config", "warning", warning)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	db, err := store.Open(ctx, cfg.Database)
	if err != nil {
		return fmt.Errorf("database: %w", err)
	}
	storeLayer := store.New(db, cfg.DataKey, cfg.KeyVersion)
	defer storeLayer.Close()

	issuer := auth.NewIssuer(cfg.JWT.Secret, cfg.JWT.Issuer, cfg.JWT.Audience, cfg.JWT.AccessTTL)
	// The deterministic provider keeps local runs network-free; the OpenAI-compatible adapter is
	// used only when explicitly configured (Ollama/OpenAI/OpenRouter).
	var provider llm.Provider = &llm.Fake{Scenario: cfg.LLM.FakeScenario}
	switch cfg.LLM.Provider {
	case "openai":
		provider = llm.NewOpenAI(cfg.LLM.BaseURL, cfg.LLM.APIKey, cfg.LLM.Model,
			cfg.LLM.MaxTokens, cfg.LLM.Timeout)
	case "azure":
		provider = llm.NewAzure(cfg.LLM.BaseURL, cfg.LLM.APIKey, cfg.LLM.Model, cfg.LLM.MaxInputTokens,
			cfg.LLM.MaxTokens, cfg.LLM.Timeout)
	}
	api := httpapi.New(storeLayer, cfg, issuer, logger, provider)
	if cfg.CategoryLLM.Enabled {
		api.CategoryClassifier = categoryllm.NewAzure(cfg.CategoryLLM.BaseURL, cfg.CategoryLLM.APIKey,
			cfg.CategoryLLM.Deployment, cfg.CategoryLLM.Model, cfg.CategoryLLM.Timeout)
	}
	// Gmail API integration is opt-in: without Google Cloud credentials every other feature keeps
	// working and the Gmail routes answer 503.
	var gmailCoordinator *gmail.Coordinator
	if cfg.Gmail.Enabled {
		var gmailProvider gmail.Provider
		var exchanger gmail.TokenExchanger
		devFake := cfg.Gmail.Provider == "fake"
		if devFake {
			// Development/UAT fixture provider: no Google account, no network. The config loader
			// already refused this combination outside APP_ENV=development.
			fakeProvider, loadErr := gmail.LoadDevFixture(cfg.Gmail.DevFixtureFile,
				cfg.Gmail.DevScenario)
			if loadErr != nil {
				logger.Error("gmail_dev_fixture_invalid", "error", "fixture_load_failed")
				os.Exit(1)
			}
			gmailProvider = fakeProvider
			tokens := gmail.TokenSet{AccessToken: "dev-access-token",
				RefreshToken: "dev-refresh-token", Expiry: time.Now().Add(time.Hour),
				Scope: cfg.Gmail.Scope}
			exchanger = &gmail.FakeExchanger{AcceptAnyCode: true, DefaultTokens: tokens,
				ByRefresh: map[string]gmail.TokenSet{"dev-refresh-token": tokens}}
		} else {
			gmailProvider = gmail.NewGoogleProvider(nil)
			exchanger = gmail.NewOAuth(gmail.OAuthConfig{
				ClientID:     cfg.Gmail.ClientID,
				ClientSecret: cfg.Gmail.ClientSecret,
				RedirectURI:  cfg.Gmail.RedirectURI,
				AuthURL:      cfg.Gmail.AuthURL,
				TokenURL:     cfg.Gmail.TokenURL,
				RevokeURL:    cfg.Gmail.RevokeURL,
				Scopes:       []string{cfg.Gmail.Scope},
			})
		}
		gmailService := gmail.NewService(storeLayer, gmailProvider, exchanger, gmail.Settings{
			RedirectURI:      cfg.Gmail.RedirectURI,
			Mode:             cfg.Gmail.Mode,
			AppDeepLink:      cfg.Gmail.AppDeepLink,
			TopicName:        cfg.Gmail.TopicName,
			Scope:            cfg.Gmail.Scope,
			StateTTL:         cfg.Gmail.StateTTL,
			BackfillMonths:   cfg.Gmail.BackfillMonths,
			PageSize:         cfg.Gmail.PageSize,
			MaxPagesPerRun:   cfg.Gmail.MaxPagesPerRun,
			WatchRenewBefore: cfg.Gmail.WatchRenewBefore,
			DeltaInterval:    cfg.Gmail.DeltaInterval,
			SyncCooldown:     cfg.Gmail.SyncCooldown,
			DevFake:          devFake,
			DevScenario:      cfg.Gmail.DevScenario,
		}, logger)
		// Push is opt-in: only push mode builds the OIDC verifier and registers the Pub/Sub route.
		var verifier gmail.PushVerifier
		if cfg.Gmail.Mode == "push" {
			verifier = gmail.NewOIDCVerifier(gmail.OIDCConfig{
				Audience:       cfg.Gmail.PushAudience,
				ServiceAccount: cfg.Gmail.PushServiceAccount,
				JWKSURL:        cfg.Gmail.JWKSURL,
			})
		}
		// The Gmail worker imports server-side, so it must be the one that starts the automatic
		// categorization window: the Android client cannot know about backfilled rows.
		gmailService.Categories = api
		// Delta-only notification events are persisted by the store after a committed batch.
		gmailService.Notifier = storeLayer
		api.SetGmail(gmailService, verifier)
		gmailCoordinator = &gmail.Coordinator{Service: gmailService, Interval: cfg.Gmail.WorkerInterval,
			Log: logger}
		gmailCoordinator.Start()
	}
	// Delta push delivery is a separate opt-in transport. Without FCM configuration the durable
	// notification_deliveries rows stay PENDING and no delivery success is claimed.
	var pushCancel context.CancelFunc
	if cfg.FCM.Enabled {
		tokenSource, err := fcmTokenSource(cfg.FCM)
		if err != nil {
			return err
		}
		sender, err := push.NewFCMSender(cfg.FCM.ProjectID, cfg.FCM.Endpoint, nil, tokenSource)
		if err != nil {
			return err
		}
		pushContext, cancel := context.WithCancel(context.Background())
		pushCancel = cancel
		pushWorker := &push.Worker{Store: storeLayer, Sender: sender, Log: logger,
			Interval: cfg.FCM.WorkerInterval, MaxAttempts: cfg.FCM.MaxAttempts}
		go pushWorker.Run(pushContext)
	}
	// Durable recovery worker: reclaims jobs whose owning request/process died, applies the
	// bounded transient-retry policy and sweeps orphaned reservations.
	worker := httpapi.NewCategoryWorker(api)
	if cfg.CategoryLLM.Enabled {
		worker.Start()
	}
	// CR-005 retention schedule: off unless explicitly enabled. It is report-only unless
	// deletion is separately enabled with the internal token configured (config.Load enforces it).
	retentionWorker := httpapi.NewRetentionWorker(api)
	if cfg.Retention.SweepEnabled {
		retentionWorker.Start()
	}
	// R-08 deletion schedule: a separate worker, off unless explicitly enabled. Operators who
	// prefer an external cron can leave this off and run `sweep --once` instead.
	deletionWorker := httpapi.NewDeletionWorker(api)
	if cfg.Deletion.SweepEnabled {
		deletionWorker.Start()
	}
	server := &http.Server{
		Addr:              fmt.Sprintf(":%d", cfg.Port),
		Handler:           api.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      35 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	errs := make(chan error, 1)
	go func() {
		logger.Info("started", "port", cfg.Port, "env", cfg.Env)
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errs <- err
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	select {
	case err := <-errs:
		return err
	case <-stop:
		logger.Info("shutdown_requested")
	}
	// STOP the worker first so it cannot grab provider slots while HTTP drains; jobs it held are
	// reclaimed by the next process after their lease expires (recovery path, not data loss).
	if cfg.CategoryLLM.Enabled {
		worker.Stop()
	}
	if pushCancel != nil {
		pushCancel()
	}
	if gmailCoordinator != nil {
		gmailCoordinator.Stop()
	}
	if cfg.Retention.SweepEnabled {
		retentionWorker.Stop()
	}
	if cfg.Deletion.SweepEnabled {
		deletionWorker.Stop()
	}
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer shutdownCancel()
	return server.Shutdown(shutdownCtx)
}

// fcmTokenSource resolves the single configured sender identity. Access-token forms are a
// short-lived UAT seam; a service-account key remains the production path. The token value is
// only kept in memory and is never logged.
func fcmTokenSource(cfg config.FCM) (push.TokenSource, error) {
	switch {
	case strings.TrimSpace(cfg.CredentialsJSON) != "":
		return push.NewServiceAccountTokenSource(cfg.CredentialsJSON, nil)
	case strings.TrimSpace(cfg.AccessToken) != "":
		return push.NewStaticTokenSource(cfg.AccessToken)
	case strings.TrimSpace(cfg.AccessTokenFile) != "":
		raw, err := os.ReadFile(cfg.AccessTokenFile)
		if err != nil {
			return nil, fmt.Errorf("read FCM_ACCESS_TOKEN_FILE: %w", err)
		}
		return push.NewStaticTokenSource(string(raw))
	default:
		return nil, errors.New("FCM sender identity is not configured")
	}
}
