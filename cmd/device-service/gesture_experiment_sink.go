package main

import (
	"bytes"
	"context"
	"io"
	"os/exec"
	"time"
)

// gestureExperimentSink mirrors the bounded experiment events to a fixed
// logcat tag so the offline calibration driver can correlate frame facts.
// This file exists only in the isolated experiment build.
type gestureExperimentSink struct{ stderr io.Writer }

func (w gestureExperimentSink) Write(line []byte) (int, error) {
	n, err := w.stderr.Write(line)
	_, event, _ := bytes.Cut(line, []byte(" "))
	if bytes.HasPrefix(event, []byte("DEBUG gesture.experiment.")) {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = exec.CommandContext(ctx, "/system/bin/log", "-p", "i", "-t", "MobileUseGestureExperiment",
			string(bytes.TrimSuffix(line, []byte{'\n'}))).Run()
	}
	return n, err
}
