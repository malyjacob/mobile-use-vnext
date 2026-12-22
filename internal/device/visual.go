package device

const (
	VisualAuto      = "auto"
	VisualRenderer  = "renderer"
	VisualScreencap = "screencap"
	VisualGeometry  = "geometry"
)

// VisualRequest binds one read to the session display and freshly probed SFID.
type VisualRequest struct {
	Display Display
	Track   string
	Max     int
	Since   uint64
}

func (q VisualRequest) Valid() bool {
	d := q.Display
	if q.Max < 32 || q.Max > 256 || d.Width < 1 || d.Height < 1 || d.Width > 16384 || d.Height > 16384 || d.Rotation < 0 || d.Rotation > 3 {
		return false
	}
	switch q.Track {
	case VisualAuto, VisualScreencap, VisualGeometry:
		return q.Since == 0
	case VisualRenderer:
		// The renderer track follows the logical rotation; the generic check
		// above already bounds Rotation to [0, 3].
		return d.ID > 0 && d.Generation != ""
	}
	return false
}

// VisualSample is immutable and lives only for one action. SameFrame carries
// no pixels and is valid only in reply to a matching renderer sequence.
// NoFrame explicitly skips an auto read on a fresh virtual display.
type VisualSample struct {
	Display       Display
	Track         string
	Frame         uint64
	SameFrame     bool
	NoFrame       bool
	Width, Height int
	RGB           []byte
}
