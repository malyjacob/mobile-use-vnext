package main

import (
	"context"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/android"
	"github.com/malyjacob/mobile-use-vnext/internal/android/shizuku"
	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/engine"
	"github.com/malyjacob/mobile-use-vnext/internal/eventlog"
)

// coordinateShizuku serializes publication and loss of each authenticated
// connection while preparation runs outside its event loop.
func coordinateShizuku(ctx context.Context, listener shizukuListener, dev *android.Device,
	eng *engine.Engine, logger *eventlog.Logger) {
	for ctx.Err() == nil {
		channel, err := listener.Accept(ctx)
		if err != nil {
			if ctx.Err() == nil {
				logger.Event(eventlog.Warn, "device.prepare_failed", eventlog.Str("code", android.CodeAvailability))
			}
			return
		}
		if err := dev.BindShizukuChannel(channel); err != nil {
			channel.Close()
			continue
		}
		serveShizukuChannel(ctx, channel, dev, eng, logger)
	}
}

func serveShizukuChannel(ctx context.Context, channel *shizuku.Channel, dev *android.Device,
	eng *engine.Engine, logger *eventlog.Logger) {
	generation := channel.Generation()
	bound, cancel := context.WithCancel(device.WithTransportGeneration(ctx, generation))
	defer cancel()
	defer channel.Close()
	prepared := make(chan struct{})
	go prepareShizuku(bound, dev, logger, prepared)

	select {
	case <-prepared:
		published := false
		channel.Guard(func() {
			if ctx.Err() == nil {
				published = eng.SetDeviceGenerationReadyWithCapabilities(
					generation, dev.RootAvailable(bound), channel.Done())
			}
		})
		if published {
			logger.Event(eventlog.Info, "device.ready")
			go eng.RetryRecovery(context.WithoutCancel(bound))
		}
	case <-ctx.Done():
	case <-channel.Done():
	}

	select {
	case <-ctx.Done():
		// Request shutdown of this exact handle while its bridge is still open.
		// Closing the bridge also retires the App's lifetime pipe independently.
		stopCtx, stop := context.WithTimeout(device.WithTransportGeneration(context.Background(), generation), 4*time.Second)
		_ = dev.StopU2(stopCtx)
		stop()
	case <-channel.Done():
		cancel()
		if ctx.Err() == nil {
			eng.HandleDeviceDisconnected(generation)
		}
	}
}

func prepareShizuku(ctx context.Context, dev *android.Device, logger *eventlog.Logger, ready chan<- struct{}) {
	for ctx.Err() == nil {
		attempt, cancel := context.WithTimeout(ctx, 45*time.Second)
		err := dev.Prepare(attempt)
		if err == nil {
			err = dev.EnsureU2(attempt)
		}
		if err == nil {
			err = dev.CheckShizukuPermission(attempt)
		}
		cancel()
		if err == nil {
			close(ready)
			return
		}
		if ctx.Err() != nil {
			return
		}
		logger.Event(eventlog.Warn, "device.prepare_failed", eventlog.Str("code", android.CodeOf(err)))
		timer := time.NewTimer(5 * time.Second)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}
