package main

import (
	"context"
	"crypto/tls"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"binome/internal/api"
	"binome/internal/db"
	"binome/internal/logging"
	"binome/internal/mcp"
	"binome/internal/version"
	"binome/web"
)

func main() {
	// Check if invoked as 'binome mcp' subcommand
	subcommand := ""
	if len(os.Args) > 1 && !strings.HasPrefix(os.Args[1], "-") {
		subcommand = strings.ToLower(strings.TrimSpace(os.Args[1]))
		if subcommand == "mcp" || subcommand == "serve" {
			os.Args = append([]string{os.Args[0]}, os.Args[2:]...)
		}
	}

	port := flag.Int("port", getEnvInt("PORT", 8080), "HTTP/HTTPS server port")
	host := flag.String("host", getEnv("HOST", "0.0.0.0"), "HTTP/HTTPS server bind host")
	dbPath := flag.String("db", getEnv("DB_PATH", filepath.Join("data", "binome.db")), "Path to SQLite database")
	enableTLS := flag.Bool("tls", getEnvBool("ENABLE_TLS", false), "Enable TLS / HTTPS")
	// Log verbosity: LOG_LEVEL env or --log-level (off|error|warn|info|debug).
	// Only errors/fatals print at "error"; request/response chatter needs "debug".
	logLevel := flag.String("log-level", getEnv("LOG_LEVEL", "info"), "Console log level: off|error|warn|info|debug (default info)")
	tlsCert := flag.String("tls-cert", getEnv("TLS_CERT", ""), "Path to custom TLS certificate file")
	tlsKey := flag.String("tls-key", getEnv("TLS_KEY", ""), "Path to custom TLS private key file")
	authUser := flag.String("auth-user", getEnv("AUTH_USER", ""), "HTTP Basic Auth username")
	authPass := flag.String("auth-pass", getEnv("AUTH_PASSWORD", ""), "HTTP Basic Auth password")
	authDisabled := flag.Bool("auth-disabled", getEnvBool("AUTH_DISABLED", false), "Explicitly disable HTTP authentication (only use behind an external auth proxy)")
	mcpStdio := flag.Bool("mcp-stdio", getEnvBool("MCP_STDIO", false), "Run as an MCP server over standard I/O (stdio)")
	mcpReadOnly := flag.Bool("mcp-read-only", getEnvBool("MCP_READ_ONLY", false), "Restrict MCP and SSH API tools to read-only operations")
	mcpAllowDangerous := flag.Bool("mcp-allow-dangerous", getEnvBool("MCP_ALLOW_DANGEROUS", false), "Disable default MCP command safety blacklist")
	mcpMaxTransferBytes := flag.Int64("mcp-max-transfer-bytes", getEnvInt64("MCP_MAX_TRANSFER_BYTES", 0), "Optional maximum bytes per SFTP transfer (0 = unlimited for streaming)")
	showVersion := flag.Bool("version", false, "Print version and exit")
	flag.Parse()

	if *showVersion || subcommand == "version" {
		fmt.Printf("binome %s\n", version.String())
		return
	}

	if !logging.SetLevel(*logLevel) {
		// Invalid verbosity: refuse to start rather than silently guess a default.
		log.Fatalf("Fatal: invalid log level %q (accepted: off|error|warn|info|debug)", *logLevel)
	}

	guardrails := mcp.Guardrails{
		BlockDangerous:   !*mcpAllowDangerous,
		ReadOnly:         *mcpReadOnly,
		MaxTransferBytes: *mcpMaxTransferBytes,
	}

	// Stdio MCP Server Mode
	if subcommand == "mcp" || *mcpStdio {
		log.SetOutput(os.Stderr)
		logging.Infof("[binome-mcp] Starting Stdio MCP Server (db=%s, read_only=%v, block_dangerous=%v)", *dbPath, guardrails.ReadOnly, guardrails.BlockDangerous)

		store, err := db.New(*dbPath)
		if err != nil {
			log.Fatalf("Fatal: Database initialization error: %v", err)
		}
		defer store.Close()

		mcpSrv := mcp.NewServer(store, guardrails)
		defer mcpSrv.Close()

		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()

		if err := mcpSrv.ServeStdio(ctx, os.Stdin, os.Stdout); err != nil && err != context.Canceled {
			log.Fatalf("[binome-mcp] Stdio server error: %v", err)
		}
		return
	}

	logging.Infof("Starting Binôme Native Server (%s)...", version.String())
	logging.Infof("Log level: %s | Database path: %s", strings.ToUpper(*logLevel), *dbPath)

	// Initialize embedded SQLite database (with AES-256-GCM encryption at rest)
	store, err := db.New(*dbPath)
	if err != nil {
		log.Fatalf("Fatal: Database initialization error: %v", err)
	}
	defer store.Close()

	keySource, keyID := store.CipherInfo()
	// Always visible: encryption at rest is a security-critical notice.
	logging.Warnf("Security: SQLite credentials encrypted at rest (AES-256-GCM, key=%s, id=%s)", keySource, keyID)

	// Initialize API server with embedded web frontend and configured MCP server
	staticFS := web.GetFileSystem()
	srv := api.NewServer(store, staticFS)
	srv.SetMCPServer(mcp.NewServer(store, guardrails))

	// Configure authentication:
	//  - Explicit AUTH_USER + AUTH_PASSWORD: verify static Basic Auth credentials.
	//  - AUTH_DISABLED=true: allow unauthenticated access (intended for Authelia/Authentik/Tailscale).
	//  - Default (fresh install): bootstrap or load a bcrypt admin password in SQLite and print
	//    the generated password once in the container logs on first start.
	authOpts := api.AuthOptions{Store: store}
	switch {
	case *authDisabled:
		// Always visible: authentication disabled is a security-critical notice.
		logging.Warnf("WARNING: HTTP authentication is DISABLED (AUTH_DISABLED=true). Only run in this mode behind an authenticating reverse proxy.")
	case *authPass != "":
		user := *authUser
		if user == "" {
			user = "admin"
		}
		authOpts.Username = user
		authOpts.Password = *authPass
		logging.Infof("Security: HTTP Basic Authentication ENABLED via environment for user: %s (API tokens supported)", user)
	default:
		user, generatedPass, err := store.BootstrapOrLoadAuth(*authUser)
		if err != nil {
			log.Fatalf("Fatal: Failed to initialize authentication: %v", err)
		}
		authOpts.UseStoreAuth = true
		// The first-run credentials banner bypasses LOG_LEVEL on purpose: if
		// suppressed, the operator could never recover the generated password.
		if generatedPass != "" {
			log.Printf("=========================================================")
			log.Printf(" FIRST-RUN BINÔME ADMIN CREDENTIALS GENERATED")
			log.Printf(" Username : %s", user)
			log.Printf(" Password : %s", generatedPass)
			log.Printf(" (Save this password now; it is stored hashed and will not be shown again.")
			log.Printf("  Override anytime with AUTH_USER / AUTH_PASSWORD or POST /api/auth/password)")
			log.Printf("=========================================================")
		} else {
			logging.Infof("Security: HTTP Basic Authentication ENABLED for user: %s (API tokens supported)", user)
		}
	}
	handler := api.AuthMiddlewareWithOptions(authOpts, srv.Handler())

	// Configure TLS (HTTPS) if enabled
	var tlsConfig *tls.Config
	scheme := "http"
	if *enableTLS {
		scheme = "https"
		var cert tls.Certificate
		if *tlsCert != "" && *tlsKey != "" {
			logging.Infof("Security: Loading custom TLS certificate: %s", *tlsCert)
			var err error
			cert, err = tls.LoadX509KeyPair(*tlsCert, *tlsKey)
			if err != nil {
				log.Fatalf("Fatal: Failed to load TLS certificate/key pair: %v", err)
			}
		} else {
			logging.Infof("Security: Generating ephemeral self-signed ECDSA certificate for host %s...", *host)
			var err error
			cert, err = api.GenerateSelfSignedCert([]string{*host})
			if err != nil {
				log.Fatalf("Fatal: Failed to generate self-signed TLS certificate: %v", err)
			}
			logging.Infof("Security: Ephemeral self-signed TLS certificate ready.")
		}
		tlsConfig = &tls.Config{
			Certificates: []tls.Certificate{cert},
			MinVersion:   tls.VersionTLS12,
		}
	}

	addr := net.JoinHostPort(*host, fmt.Sprintf("%d", *port))
	httpServer := &http.Server{
		Addr:              addr,
		Handler:           handler,
		TLSConfig:         tlsConfig,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	// Graceful shutdown channel
	stopCh := make(chan os.Signal, 1)
	signal.Notify(stopCh, os.Interrupt, syscall.SIGTERM)

	go func() {
		logging.Infof("=========================================================")
		logging.Infof(" Binôme Native running at %s://%s", scheme, addr)
		logging.Infof(" Native Web Terminal, Dynamic SFTP (OSC 7), Monaco & Telemetry")
		logging.Infof(" MCP Endpoints: %s://%s/mcp/sse (SSE) | %s://%s/mcp (HTTP)", scheme, addr, scheme, addr)
		if *enableTLS {
			logging.Infof(" Security: HTTPS / WSS Encrypted")
		} else {
			logging.Infof(" Security: HTTP / WS Plaintext (use behind TLS reverse proxy)")
		}
		logging.Infof("=========================================================")

		var err error
		if *enableTLS {
			err = httpServer.ListenAndServeTLS("", "")
		} else {
			err = httpServer.ListenAndServe()
		}
		if err != nil && err != http.ErrServerClosed {
			log.Fatalf("Server error: %v", err)
		}
	}()

	<-stopCh
	logging.Infof("Shutting down gracefully...")
	srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := httpServer.Shutdown(ctx); err != nil {
		logging.Warnf("Server shutdown error: %v", err)
	}
	logging.Infof("Binôme exited cleanly.")
}

func getEnv(key, defaultVal string) string {
	if val := os.Getenv(key); val != "" {
		return val
	}
	return defaultVal
}

func getEnvInt(key string, defaultVal int) int {
	if val := os.Getenv(key); val != "" {
		var n int
		if _, err := fmt.Sscanf(val, "%d", &n); err == nil {
			return n
		}
	}
	return defaultVal
}

func getEnvInt64(key string, defaultVal int64) int64 {
	if val := os.Getenv(key); val != "" {
		var n int64
		if _, err := fmt.Sscanf(val, "%d", &n); err == nil {
			return n
		}
	}
	return defaultVal
}

func getEnvBool(key string, defaultVal bool) bool {
	if val := os.Getenv(key); val != "" {
		valLower := strings.ToLower(strings.TrimSpace(val))
		return valLower == "true" || valLower == "1" || valLower == "yes"
	}
	return defaultVal
}
