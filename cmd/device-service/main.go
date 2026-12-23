package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/android"
	"github.com/malyjacob/mobile-use-vnext/internal/android/shizuku"
	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/engine"
	"github.com/malyjacob/mobile-use-vnext/internal/eventlog"
	"github.com/malyjacob/mobile-use-vnext/internal/httpapi"
	"github.com/malyjacob/mobile-use-vnext/internal/imaging"
	"github.com/malyjacob/mobile-use-vnext/internal/observation"
	"github.com/malyjacob/mobile-use-vnext/internal/process"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
	"github.com/malyjacob/mobile-use-vnext/internal/store"
)

var sourceCommit = "unknown"

const (
	// The supervisor bounds a background shutdown at 6s. New HTTP admission is
	// closed immediately; the engine revokes the session at its first lock
	// acquisition and the device stop owns the 4s tail. The engine's final
	// durable save and the device stop then overlap inside one 5.5s deadline,
	// leaving 500ms against the supervisor's hard kill.
	httpShutdownBudget       = 500 * time.Millisecond
	engineShutdownBudget     = 500 * time.Millisecond
	engineCleanupGrace       = 750 * time.Millisecond
	bridgeStopBudget         = 4 * time.Second
	gracefulShutdownDeadline = 5500 * time.Millisecond
)

// shizukuListener is the authenticated accept boundary the coordinator uses.
// The production implementation is *shizuku.Listener; tests replace
// listenShizuku on platforms where the AF_UNIX listener is unavailable.
type shizukuListener interface {
	Accept(ctx context.Context) (*shizuku.Channel, error)
	Close() error
}

// listenShizuku is the injectable listener constructor. It never falls back to
// another transport.
var listenShizuku = func(socketPath, token string) (shizukuListener, error) {
	return shizuku.Listen(socketPath, token)
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

// run is the process entry point behind main. args, stdin, stdout and stderr
// are explicit so the startup contract can be tested without a second process.
func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("device-service", flag.ContinueOnError)
	flags.SetOutput(stderr)
	configPath := flags.String("config", "/opt/mobile-use-vnext/config.json", "private service config")
	logFile := flags.String("log-file", "", "optional rotating JSONL event log file path")
	watchStdinEOF := flags.Bool("watch-stdin-eof", false,
		"exit gracefully when the supervisor's keepalive stdin closes")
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
	if *logFile != "" {
		if err := eventlog.ValidateLogFilePath(*logFile); err != nil {
			fmt.Fprintf(stderr, "device-service: log file rejected: %v\n", err)
			return 2
		}
	}
	cfg, err := loadConfig(*configPath)
	if err != nil {
		fmt.Fprintf(stderr, "device-service: configuration rejected: %v\n", err)
		return 2
	}

	// The fixed runtime-directory lock is acquired before the ledger, the App
	// handshake or any Android artifact is touched.
	lock, err := acquireProcessLock(cfg.StateDir)
	if err != nil {
		fmt.Fprintln(stderr, "device-service: process lock unavailable")
		return 3
	}
	defer lock.Release()

	instanceID := engine.NewUUID()
	var logDir string
	var logSink io.Writer = stderr
	var closeSink func() error
	if *logFile != "" {
		rotating, err := eventlog.NewRotatingFile(*logFile, eventlog.ServiceMaxFileBytes, eventlog.ServiceMaxBackups)
		if err != nil {
			fmt.Fprintf(stderr, "device-service: log file rejected: %v\n", err)
			return 2
		}
		logDir = filepath.Dir(*logFile)
		logSink = rotating
		closeSink = rotating.Close
	}
	logger := eventlog.NewWithOptions(eventlog.Options{
		Out:        logSink,
		CloseSink:  closeSink,
		Component:  eventlog.ComponentService,
		InstanceID: instanceID,
	})
	defer logger.Close()
	ledger, err := store.New(cfg.StateDir)
	if err != nil {
		fmt.Fprintln(stderr, "device-service: ledger directory unavailable")
		return 4
	}
	messages, err := store.NewMessages(cfg.StateDir)
	if err != nil {
		fmt.Fprintln(stderr, "device-service: message directory unavailable")
		return 4
	}
	adapterConfig := android.Config{
		LocalJarPath:   cfg.U2JarPath,
		AppListDexPath: cfg.AppListDexPath,
		ControlPackage: cfg.ControlPackage,
		Timeout:        cfg.commandTimeout(),
	}
	deviceAdapter, err := android.NewShizuku(adapterConfig, logger)
	if err != nil {
		logger.Event(eventlog.Error, "service.start_failed", eventlog.Str("code", "device_config"))
		return 5
	}

	engineConfig := engine.DefaultConfig(instanceID, cfg.AgentName)
	engineConfig.MaintenanceEvidence = cfg.Maintenance.EvidenceEnabled
	engineConfig.SourceCommit = sourceCommit
	engineConfig.ControlPackage = cfg.ControlPackage
	if err := engineConfig.Settle.Validate(); err != nil {
		fmt.Fprintf(stderr, "device-service: settle policy rejected: %v\n", err)
		return 2
	}
	if err := engineConfig.Wait.Validate(); err != nil {
		fmt.Fprintf(stderr, "device-service: wait policy rejected: %v\n", err)
		return 2
	}
	eng := engine.New(engineConfig, logger,
		deviceAdapter, ledger,
		&observationProjector{builder: observation.NewBuilder()}, treeDiffer{},
		engine.WithImageEncoder(imageEncoder{}),
		engine.WithVisualSampler(deviceAdapter),
		engine.WithWatchEncoder(imaging.NewEncoder(imaging.Policy{
			MaxLongSide: engineConfig.WatchMaxLongSide, Quality: engineConfig.WatchQuality, MaxBytes: engineConfig.WatchMaxBytes,
		})),
		engine.WithProjectorFactory(func() engine.Projector { return &observationProjector{builder: observation.NewBuilder()} }),
		engine.WithMessageStore(messages))

	ctx, stopSignals := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stopSignals()
	processCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	if *watchStdinEOF {
		go process.WatchStdinEOF(processCtx, stdin, cancel)
	}

	// Read the durable ownership before serving anything; ordinary admission
	// stays closed until the device and paired App facts are valid.
	if err := eng.StartRecovery(processCtx); err != nil {
		logger.Event(eventlog.Error, "recovery.failed", eventlog.Str("code", "recovery"))
	}
	var bridge shizukuListener
	bridge, err = listenShizuku(cfg.Shizuku.SocketPath, cfg.Shizuku.Token)
	if err != nil {
		logger.Event(eventlog.Error, "service.start_failed", eventlog.Str("code", "device_config"))
		return 5
	}
	defer func() { _ = bridge.Close() }()
	eng.StartClock()

	server := httpapi.New(httpapi.Config{
		Host:              cfg.Server.Host,
		Port:              cfg.Server.Port,
		AgentToken:        cfg.Tokens.Agent,
		ControlToken:      cfg.Tokens.Control,
		AgentName:         cfg.AgentName,
		ServiceInstanceID: instanceID,
		ReleaseVersion:    cfg.ReleaseVersion,
		LogDir:            logDir,
		SourceCommit:      sourceCommit,
	}, eng, logger)

	// Bind before announcing readiness. A failed bind is a structural startup
	// failure with its own exit code, never an asynchronous event that lets the
	// process walk the normal stop path and return success.
	listener, err := server.Listen()
	if err != nil {
		logger.Event(eventlog.Error, "service.start_failed", eventlog.Str("code", "listen"))
		stopServerAndEngine(server, eng)
		logger.Event(eventlog.Info, "service.stop")
		return 6
	}
	if err := process.WriteReady(stdout, process.NewReadyReceipt(
		"device-service", instanceID, listener.Addr().String(),
		cfg.ReleaseVersion, protocol.ContractVersion)); err != nil {
		logger.Event(eventlog.Error, "service.start_failed", eventlog.Str("code", "readiness"))
		_ = listener.Close()
		stopServerAndEngine(server, eng)
		logger.Event(eventlog.Info, "service.stop")
		return 1
	}

	serveErr := make(chan error, 1)
	go func() { serveErr <- server.Serve(listener) }()
	logger.Event(eventlog.Info, "service.start", eventlog.Str("version", cfg.ReleaseVersion),
		eventlog.Bool("available", false))

	var stopBridge context.CancelFunc
	bridgeDone := make(chan struct{})
	var bridgeCtx context.Context
	bridgeCtx, stopBridge = context.WithCancel(context.Background())
	go func() {
		defer close(bridgeDone)
		coordinateShizuku(bridgeCtx, bridge, deviceAdapter, eng, logger)
	}()

	exitCode := 0
	select {
	case <-processCtx.Done():
	case serveErrValue := <-serveErr:
		if serveErrValue != nil {
			logger.Event(eventlog.Error, "service.serve_failed", eventlog.Str("code", "listener"))
			exitCode = 1
		}
	}
	cancel()
	stopService(server, eng, bridge, stopBridge, bridgeDone)
	logger.Event(eventlog.Info, "service.stop")
	return exitCode
}

// stopService runs the bounded EOF/SIGTERM tail. It starts the engine shutdown
// (the session is revoked at its first lock acquisition), closes the HTTP
// listener immediately, and lets the engine's final ledger save overlap the 4s
// device stop so both fit under the supervisor's 6s hard kill.
func stopService(server *httpapi.Server, eng *engine.Engine,
	bridge shizukuListener, stopBridge context.CancelFunc, bridgeDone chan struct{}) {
	started := time.Now()

	// Revoke and begin cleanup before anything else waits. The caller context
	// bounds only the engine's cleanup wait; its final durable save uses the
	// engine's own LedgerTimeout and runs concurrently with the device stop.
	engineDone := make(chan struct{})
	go func() {
		defer close(engineDone)
		engineCtx, engineCancel := context.WithTimeout(context.Background(), engineShutdownBudget)
		defer engineCancel()
		eng.Shutdown(engineCtx)
	}()

	// Shutdown closes the listener synchronously at entry, so this call stops
	// new HTTP admission immediately; only already accepted handlers get the
	// drain budget.
	httpCtx, httpCancel := context.WithTimeout(context.Background(), httpShutdownBudget)
	_ = server.Shutdown(httpCtx)
	httpCancel()

	// Give the engine's revocation and initial cleanup a short head start. If
	// the engine already finished its wait, do not delay the device stop.
	grace := engineCleanupGrace - time.Since(started)
	if grace < 0 {
		grace = 0
	}
	select {
	case <-engineDone:
	case <-time.After(grace):
	}

	stopCtx, stopCancel := context.WithTimeout(context.Background(), bridgeStopBudget)
	stopBridge()
	select {
	case <-bridgeDone:
	case <-stopCtx.Done():
	}
	_ = bridge.Close()
	stopCancel()

	// Wait for the engine tail only inside the graceful deadline. If a slow
	// ledger save is still running, the supervisor would kill the process at
	// 6s anyway; do not stretch the window ourselves.
	remaining := gracefulShutdownDeadline - time.Since(started)
	if remaining > 0 {
		select {
		case <-engineDone:
		case <-time.After(remaining):
		}
	}
}

// stopServerAndEngine is the bind/readiness failure tail. No device work has
// started, so only the accept boundary and the empty engine state need closing.
func stopServerAndEngine(server *httpapi.Server, eng *engine.Engine) {
	shutdownCtx, cancel := context.WithTimeout(context.Background(), httpShutdownBudget)
	_ = server.Shutdown(shutdownCtx)
	cancel()
	engineCtx, engineCancel := context.WithTimeout(context.Background(), engineShutdownBudget)
	eng.Shutdown(engineCtx)
	engineCancel()
}

// observationProjector adapts the pure projection package to the engine's
// small consumer interface.
type observationProjector struct {
	builder *observation.Builder
}

func (p *observationProjector) Build(capture *device.Capture) (*engine.Projection, error) {
	snapshot, err := p.builder.Build(capture)
	if err != nil {
		return nil, err
	}
	return engineProjection(snapshot), nil
}

// Candidate projects one capture without publishing its ref continuity. The
// engine commits the returned candidate at its single commit point.
func (p *observationProjector) Candidate(capture *device.Capture) (*engine.Projection, func(), error) {
	snapshot, commit, err := p.builder.Candidate(capture)
	if err != nil {
		return nil, nil, err
	}
	return engineProjection(snapshot), commit, nil
}

// CandidateAgainst projects one capture against an explicit historical baseline
// projection. It is the read-only probe of the engine's bounded multi-baseline
// pool: nothing is published until the engine calls the returned commit.
func (p *observationProjector) CandidateAgainst(prev *engine.Projection,
	capture *device.Capture) (*engine.Projection, func(), error) {
	snapshot, commit, err := p.builder.CandidateAgainst(observationSnapshot(prev), capture)
	if err != nil {
		return nil, nil, err
	}
	return engineProjection(snapshot), commit, nil
}

// Preview projects a settle sample without moving ref continuity.
func (p *observationProjector) Preview(capture *device.Capture) (*engine.Projection, error) {
	snapshot, err := p.builder.Preview(capture)
	if err != nil {
		return nil, err
	}
	return engineProjection(snapshot), nil
}

func engineProjection(snapshot *observation.Snapshot) *engine.Projection {
	return &engine.Projection{
		Tree: snapshot.Tree, Capture: snapshot.Capture, Source: snapshot.Source,
		ContextSource: snapshot.ContextSource,
	}
}

// observationSnapshot wraps one engine projection back into the pure
// observation snapshot shape a historical-baseline probe consumes. Refs are not
// part of the continuity probe, so the snapshot ref list is omitted.
func observationSnapshot(projection *engine.Projection) *observation.Snapshot {
	if projection == nil {
		return nil
	}
	return &observation.Snapshot{
		Tree: projection.Tree, Capture: projection.Capture,
		Source: projection.Source, ContextSource: projection.ContextSource,
	}
}

func (p *observationProjector) Reset() { p.builder.Reset() }

// treeDiffer adapts the pure delta algorithm to the engine interface.
type treeDiffer struct{}

func (treeDiffer) Diff(baseID string, base, current *protocol.ReadTree) (*protocol.ReadDelta, error) {
	return observation.ReadDiff(baseID, base, current)
}

// imageEncoder adapts the pure image post-processing package to the engine's
// small consumer interface. The engine decides when to call it and what the
// result means; the adapter only encodes one bounded output.
type imageEncoder struct{}

func (imageEncoder) Encode(source device.ImageSource, display device.Display,
	maxLongSide, quality, maxBytes int) (*protocol.ImageMeta, []byte, error) {
	return imaging.Encode(source, display, imaging.Policy{
		MaxLongSide: maxLongSide, Quality: quality, MaxBytes: maxBytes,
	})
}

func (imageEncoder) EncodeCrop(source device.ImageSource, display device.Display, crop protocol.Bounds, maxLongSide, quality, maxBytes int) (*protocol.ImageMeta, []byte, error) {
	return imaging.EncodeCrop(source, display, crop, imaging.Policy{MaxLongSide: maxLongSide, Quality: quality, MaxBytes: maxBytes})
}
