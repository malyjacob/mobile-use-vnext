package android

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/eventlog"
)

// artifactPushTimeout bounds one fixed-artifact copy. A caller context that
// already carries a deadline keeps precedence, like every other command here.
const artifactPushTimeout = 60 * time.Second

// errArtifactCopy marks one copy attempt that did not complete. The transport
// reports only that attempt: a missing executable or an invalid path is an
// earlier, different fact and is passed through unchanged.
var errArtifactCopy = errors.New("the artifact copy did not complete")

// artifactTransport copies one verified local file to its fixed device path.
//
// The fixed-artifact policy stays with the caller: local digest verification,
// reuse of a matching device copy, re-verification after the copy and the
// controlled error/event mapping are the same for every backend. A second
// transport (04) only replaces how the bytes travel.
type artifactTransport interface {
	// PushFile copies localPath to remotePath. It reports an unsuccessful
	// attempt as errArtifactCopy and never retries.
	PushFile(ctx context.Context, localPath, remotePath string) error
}

// adbArtifactTransport copies one file with `adb push` as exactly one argv set;
// the host never builds a shell command line for an artifact.
type adbArtifactTransport struct {
	device *Device
}

func (t *adbArtifactTransport) PushFile(ctx context.Context, localPath, remotePath string) error {
	if t == nil || t.device == nil {
		return errNilDevice
	}
	if localPath == "" || remotePath == "" {
		return newErr(CodeInvalidArgs, "the artifact path is not configured", nil)
	}
	d := t.device
	exe, err := d.exePath()
	if err != nil {
		return err
	}
	result, err := d.run(ctx, artifactPushTimeout, exe, d.adbArgs("push", localPath, remotePath)...)
	if err != nil || result.ExitCode != 0 {
		return errArtifactCopy
	}
	return nil
}

// pinnedArtifact is one fixed local file whose device copy must carry a pinned
// digest. The caller owns the local verification, the controlled error text,
// the whitelisted event and the moment the artifact is prepared.
type pinnedArtifact struct {
	localPath    string
	remotePath   string
	digest       string
	pushFailed   error
	verifyFailed error
	event        string
	// timed selects whether the push event carries an elapsed time, so the
	// existing JAR and DEX event shapes stay unchanged.
	timed bool
}

// u2Artifact is the fixed server JAR contract.
func u2Artifact(localPath, remotePath string) pinnedArtifact {
	return pinnedArtifact{
		localPath:    localPath,
		remotePath:   remotePath,
		digest:       expectedArtifactDigest(),
		pushFailed:   newErr(CodeArtifact, "the u2 artifact could not be pushed", nil),
		verifyFailed: newErr(CodeArtifact, "the pushed u2 artifact did not verify", nil),
		event:        "android.u2.pushed",
	}
}

// appListArtifact is the fixed app discovery helper contract.
func appListArtifact(localPath, remotePath string) pinnedArtifact {
	return pinnedArtifact{
		localPath:    localPath,
		remotePath:   remotePath,
		digest:       AppListDexSHA256,
		pushFailed:   newErr(CodeArtifact, "the app list helper could not be pushed", nil),
		verifyFailed: newErr(CodeArtifact, "the pushed app list helper did not verify", nil),
		event:        "android.applist.pushed",
		timed:        true,
	}
}

// ensurePinnedArtifact reuses a device copy whose digest already matches,
// otherwise copies the verified local file once and re-reads the device digest.
// A copy that does not verify is refused, never started or used.
func (d *Device) ensurePinnedArtifact(ctx context.Context, art pinnedArtifact) error {
	if d.remoteHashOf(ctx, art.remotePath) == art.digest {
		return nil
	}
	started := time.Now()
	if err := d.artifacts().PushFile(ctx, art.localPath, art.remotePath); err != nil {
		if errors.Is(err, errArtifactCopy) {
			return art.pushFailed
		}
		return err
	}
	if d.remoteHashOf(ctx, art.remotePath) != art.digest {
		return art.verifyFailed
	}
	if art.timed {
		d.logEvent(eventlog.Info, art.event,
			eventlog.Int("count", 1),
			eventlog.Duration("ms", time.Since(started)))
		return nil
	}
	d.logEvent(eventlog.Info, art.event, eventlog.Int("count", 1))
	return nil
}

// remoteHashOf reads one device copy's SHA-256, returning "" when it is absent
// or unreadable. A missing remote file is expected before the first push.
func (d *Device) remoteHashOf(ctx context.Context, path string) string {
	if path == "" {
		return ""
	}
	result, err := d.Shell(ctx, "sha256sum "+shellQuote(path))
	if err != nil || result.ExitCode != 0 {
		return ""
	}
	sum := firstField(result.Stdout)
	if !isHex64(sum) {
		return ""
	}
	return strings.ToLower(sum)
}

// artifacts returns the configured artifact transport. New always installs the
// ADB implementation; the fallback keeps a Device built outside New working.
func (d *Device) artifacts() artifactTransport {
	if d == nil {
		return nil
	}
	if d.transport != nil {
		return d.transport
	}
	return &adbArtifactTransport{device: d}
}
