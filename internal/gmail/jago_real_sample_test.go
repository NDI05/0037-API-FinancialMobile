package gmail

import (
	"os"
	"testing"

	"github.com/pam/recap/backend-go/internal/store"
)

// TestJagoRealSampleParses is gated on the owner-provided attachment path. It never logs or stores
// the message body, identities, addresses, amounts, or message IDs: only the status, method,
// direction, reason, and field-presence booleans. The file is read locally by the test process and
// is never copied into the repository.
func TestJagoRealSampleParses(t *testing.T) {
	path := os.Getenv("PAM_JAGO_SAMPLE")
	if path == "" {
		t.Skip("PAM_JAGO_SAMPLE not set")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read real sample: %v", err)
	}
	decoded, err := DecodeMessage(raw)
	if err != nil {
		t.Fatalf("decode real sample: %v", err)
	}
	parsed := ParseJagoNotification(decoded)
	t.Logf("real sample: status=%s method=%s direction=%s reason=%s",
		parsed.Status, parsed.MethodCode, parsed.Direction, parsed.Reason)
	if parsed.Status != "PARSED" || parsed.MethodCode != store.MethodTransfer ||
		parsed.Direction != "DEBIT" || parsed.Reason != "" {
		t.Fatalf("real sample status/method/direction/reason = %s/%s/%s/%s, "+
			"want PARSED/%s/DEBIT/empty", parsed.Status, parsed.MethodCode, parsed.Direction,
			parsed.Reason, store.MethodTransfer)
	}
	if parsed.AmountMinor <= 0 || parsed.EventAt.IsZero() || parsed.MerchantLabel == "" {
		t.Fatalf("real sample missing required fields: amount_present=%v event_present=%v "+
			"merchant_present=%v", parsed.AmountMinor > 0, !parsed.EventAt.IsZero(),
			parsed.MerchantLabel != "")
	}
}
