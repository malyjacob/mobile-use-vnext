// Command device-mcp is the MCP adapter. It exposes one Streamable HTTP entry
// and shares one tool registration, schema, strict admission and result
// projection from internal/mcp. stdout carries only the single readiness line
// after the listener binds; every diagnostic goes to stderr. The service Agent
// credential stays in the private configuration and is never a tool parameter
// or a log field.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/malyjacob/mobile-use-vnext/internal/client"
	"github.com/malyjacob/mobile-use-vnext/internal/eventlog"
	mcpserver "github.com/malyjacob/mobile-use-vnext/internal/mcp"
	"github.com/malyjacob/mobile-use-vnext/internal/process"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

const (
	// The supervisor waits 3s for this role during a background shutdown; the
	// HTTP drain must finish inside that window.
	httpShutdownBudget = 2 * time.Second
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr, os.LookupEnv))
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer,
	lookupEnv func(string) (string, bool)) int {
	flags := flag.NewFlagSet("device-mcp", flag.ContinueOnError)
	flags.SetOutput(stderr)
	configPath := flags.String("config", "", "private MCP adapter config")
	transport := flags.String("transport", "", "transport override: http")
	watchStdinEOF := flags.Bool("watch-stdin-eof", false,
		"exit gracefully when the supervisor's keepalive stdin closes")
	resultModeValue := flags.String("result-mode", "", "default result mode: both, text, or structured")
	logFile := flags.String("log-file", "", "optional rotating JSONL log file path")
	showVersion := flags.Bool("version", false, "print release version")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if *showVersion {
		fmt.Fprintln(stdout, protocol.ReleaseVersion)
		return 0
	}
	resultMode, err := configuredResultMode(flags, *resultModeValue, lookupEnv)
	if err != nil {
		fmt.Fprintln(stderr, "device-mcp: invalid result mode:", err)
		return 2
	}
	if *configPath == "" {
		fmt.Fprintln(stderr, "device-mcp: -config is required")
		return 2
	}
	if *transport != "" && *transport != "http" {
		fmt.Fprintln(stderr, "device-mcp: -transport must be http")
		return 2
	}
	var logOut io.Writer = stderr
	var closeSink func() error
	if *logFile != "" {
		if err := eventlog.ValidateLogFilePath(*logFile); err != nil {
			fmt.Fprintln(stderr, "device-mcp: invalid -log-file")
			return 2
		}
		rotating, err := eventlog.NewRotatingFile(*logFile, eventlog.MCPMaxFileBytes, eventlog.MCPMaxBackups)
		if err != nil {
			fmt.Fprintln(stderr, "device-mcp: invalid -log-file")
			return 2
		}
		logOut = rotating
		closeSink = rotating.Close
	}
	cfg, err := loadConfig(*configPath)
	if err != nil {
		fmt.Fprintln(stderr, "device-mcp: configuration rejected:", err)
		return 2
	}

	instanceID, err := process.NewUUID()
	if err != nil {
		logger := eventlog.NewWithOptions(eventlog.Options{
			Out:       logOut,
			CloseSink: closeSink,
			Component: eventlog.ComponentMCP,
		})
		logger.Event(eventlog.Error, "mcp.start_failed", eventlog.Str("code", "instance_id"))
		logger.Close()
		return 1
	}
	logger := eventlog.NewWithOptions(eventlog.Options{
		Out:        logOut,
		CloseSink:  closeSink,
		Component:  eventlog.ComponentMCP,
		InstanceID: instanceID,
	})
	defer logger.Close()
	service, err := client.New(client.Config{
		BaseURL: cfg.Service.BaseURL, AgentToken: cfg.Service.AgentToken,
	})
	if err != nil {
		logger.Event(eventlog.Error, "mcp.config_failed", eventlog.Str("code", "service_client"))
		return 2
	}
	server, err := mcpserver.NewServer(mcpserver.Options{
		Client: service, Logger: logger, Version: protocol.ReleaseVersion,
		DefaultResultMode: resultMode,
	})
	if err != nil {
		logger.Event(eventlog.Error, "mcp.start_failed", eventlog.Str("code", "tool_registration"))
		return 3
	}

	signalCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithCancel(signalCtx)
	defer cancel()
	if *watchStdinEOF {
		go process.WatchStdinEOF(ctx, stdin, cancel)
	}
	return serveHTTP(ctx, cfg, server, logger, resultMode, stdout, instanceID)
}

func configuredResultMode(flags *flag.FlagSet, flagValue string, lookupEnv func(string) (string, bool)) (mcpserver.ResultMode, error) {
	if flags == nil || lookupEnv == nil {
		return mcpserver.ResultModeBoth, errors.New("result mode configuration is unavailable")
	}
	explicit := false
	flags.Visit(func(current *flag.Flag) {
		if current.Name == "result-mode" {
			explicit = true
		}
	})
	if explicit {
		return mcpserver.ParseResultMode(flagValue)
	}
	if value, present := lookupEnv(mcpserver.ResultModeEnv); present {
		return mcpserver.ParseResultMode(value)
	}
	return mcpserver.ResultModeText, nil
}

func logMCPStart(logger *eventlog.Logger, mode string, resultMode mcpserver.ResultMode) {
	logger.Event(eventlog.Info, "mcp.start",
		eventlog.Str("mode", mode),
		eventlog.Int("count", mcpserver.ToolCount()),
		eventlog.Str("result_mode", resultMode.String()),
	)
}

// serveHTTP runs the Streamable HTTP entry behind its own bearer identity and
// origin allowlist. Modern MCP requests stay stateless per request; legacy
// sessions live only in memory and never become device session authority.
func serveHTTP(ctx context.Context, cfg *Config, server *sdk.Server, logger *eventlog.Logger,
	resultMode mcpserver.ResultMode, stdout io.Writer, instanceID string) int {
	handler := mcpserver.NewHTTPHandler(server, mcpserver.HTTPConfig{
		Token:          cfg.HTTP.Token,
		AllowedOrigins: cfg.HTTP.AllowedOrigins,
		Logger:         logger,
	})
	httpServer := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    32 * 1024,
	}
	httpServer.RegisterOnShutdown(func() {
		closeMCPSessions(server, logger)
	})
	listener, err := net.Listen("tcp", cfg.HTTP.Listen)
	if err != nil {
		logger.Event(eventlog.Error, "mcp.start_failed", eventlog.Str("code", "listen"))
		return 4
	}
	if err := process.WriteReady(stdout, process.NewReadyReceipt(
		"device-mcp", instanceID, listener.Addr().String(),
		protocol.ReleaseVersion, protocol.ContractVersion)); err != nil {
		logger.Event(eventlog.Error, "mcp.start_failed", eventlog.Str("code", "readiness"))
		_ = listener.Close()
		return 1
	}
	logMCPStart(logger, "http", resultMode)
	serveErr := make(chan error, 1)
	go func() { serveErr <- httpServer.Serve(listener) }()
	exitCode := 0
	select {
	case <-ctx.Done():
	case err := <-serveErr:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Event(eventlog.Error, "mcp.stopped", eventlog.Str("code", "http"))
			exitCode = 1
		}
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), httpShutdownBudget)
	defer cancel()
	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		// Force-close remaining connections so the process exits inside the
		// supervisor's 3s window. This does not prove interrupted device work
		// finished cleanup.
		_ = httpServer.Close()
	}
	return exitCode
}

// closeMCPSessions starts closing every SDK session concurrently so idle
// hanging GET SSE streams unblock during HTTP shutdown. Each Close call may
// still wait for its own in-flight requests; Shutdown's budget remains the
// outer bound and httpServer.Close is the forced fallback.
func closeMCPSessions(server *sdk.Server, logger *eventlog.Logger) {
	if server == nil {
		return
	}
	closedCount := 0
	for session := range server.Sessions() {
		closedCount++
		go func(session *sdk.ServerSession) {
			_ = session.Close()
		}(session)
	}
	if closedCount > 0 {
		logger.Event(eventlog.Info, "mcp.session.closed",
			eventlog.Str("reason", "shutdown"),
			eventlog.Int("count", closedCount),
		)
	}
}
