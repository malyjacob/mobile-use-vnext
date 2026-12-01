package device

import "context"

// TransportGeneration identifies one authenticated device connection for the
// lifetime of a service process. Zero denotes a transport without generations.
type TransportGeneration uint64

type transportGenerationKey struct{}

// WithTransportGeneration binds device I/O to the connection selected by the
// caller. An adapter must not replace that generation after reconnecting.
func WithTransportGeneration(ctx context.Context, generation TransportGeneration) context.Context {
	if generation == 0 {
		return ctx
	}
	return context.WithValue(ctx, transportGenerationKey{}, generation)
}

// TransportGenerationOf returns the connection bound to this work, if any.
func TransportGenerationOf(ctx context.Context) TransportGeneration {
	if ctx == nil {
		return 0
	}
	generation, _ := ctx.Value(transportGenerationKey{}).(TransportGeneration)
	return generation
}
