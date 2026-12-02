package httpapi

import (
	_ "embed"
	"net/http"
)

// openAPISpec is the canonical runtime contract. It is embedded so the served document can never
// drift from the compiled binary. TestOpenAPICoversActualRoutes keeps it aligned with the route
// table in server.go.
//
//go:embed openapi.json
var openAPISpec []byte

// swaggerHTML loads Swagger UI from a pinned CDN build. The document itself is local, so the
// page works offline only for the HTML; interactive "Try it out" needs the CDN assets.
const swaggerHTML = `<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>Finance Mobile v0.3 API</title>
  <link rel="stylesheet" href="https://cdn.jsdelivr.net/npm/swagger-ui-dist@5.17.14/swagger-ui.css">
  <style>body{margin:0;background:#fafafa}</style>
</head>
<body>
  <div id="swagger-ui"></div>
  <script src="https://cdn.jsdelivr.net/npm/swagger-ui-dist@5.17.14/swagger-ui-bundle.js" crossorigin></script>
  <script>
    window.ui = SwaggerUIBundle({
      url: "/openapi.json",
      dom_id: "#swagger-ui",
      deepLinking: true,
      displayRequestDuration: true,
      persistAuthorization: true,
      tryItOutEnabled: true
    });
  </script>
</body>
</html>
`

// openAPIDocument serves the embedded spec. It is intentionally unauthenticated: the document is
// a synthetic contract and contains no runtime data or secrets. Handlers enforce auth.
func (s *Server) openAPIDocument(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(openAPISpec)
}

// swaggerUI serves the interactive viewer for the local document.
func (s *Server) swaggerUI(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(swaggerHTML))
}
