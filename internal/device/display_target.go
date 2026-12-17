package device

import "context"

// DisplayTarget identifies a logical display and its create command.
type DisplayTarget struct {
	ID         int    // Zero denotes an unknown ID or the primary display.
	Generation string // Empty denotes the primary display.
}

func (t DisplayTarget) Virtual() bool { return t.Generation != "" }
func (t DisplayTarget) Primary() bool { return !t.Virtual() && t.ID == 0 }

type appInstanceKey struct{}
type displayGenerationKey struct{}

func WithAppInstance(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, appInstanceKey{}, id)
}

func AppInstanceOf(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	id, _ := ctx.Value(appInstanceKey{}).(string)
	return id
}

func WithDisplayGeneration(ctx context.Context, generation string) context.Context {
	return context.WithValue(ctx, displayGenerationKey{}, generation)
}

func DisplayGenerationOf(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	generation, _ := ctx.Value(displayGenerationKey{}).(string)
	return generation
}

// Only additional surface checks for optional samples use the bounded visual
// worker. Normal display probes retain their existing command semantics.
type visualProbeKey struct{}

func WithVisualProbe(ctx context.Context) context.Context {
	return context.WithValue(ctx, visualProbeKey{}, true)
}

func IsVisualProbe(ctx context.Context) bool {
	return ctx.Value(visualProbeKey{}) == true
}
