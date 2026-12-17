package shizuku

import (
	"fmt"
	"strconv"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
)

// VisualCommand also supplies the canonical form used to reject duplicate,
// reordered, non-decimal or trailing fields at the channel boundary.
func VisualCommand(q device.VisualRequest, until int64) string {
	return fmt.Sprintf("track=%s&max=%d&since=%d&w=%d&h=%d&rot=%d&until=%d", q.Track, q.Max, q.Since, q.Display.Width, q.Display.Height, q.Display.Rotation, until)
}

func validVisualRequest(r Request) bool {
	sfid, err := strconv.ParseUint(r.SFID, 10, 64)
	if err != nil || strconv.FormatUint(sfid, 10) != r.SFID || !displayUUID.MatchString(r.AppInstance) || (r.CreateCommand != "" && !displayUUID.MatchString(r.CreateCommand)) || r.TimeoutMS < 1 || len(r.Command) > 160 || r.Bearer != "" {
		return false
	}
	var q device.VisualRequest
	var until int64
	if r.CreateCommand != "" {
		q.Display.ID = 1
		q.Display.Generation = r.CreateCommand
	}
	for _, track := range []string{device.VisualAuto, device.VisualScreencap, device.VisualGeometry, device.VisualRenderer} {
		q.Track = track
		_, err = fmt.Sscanf(r.Command, "track="+track+"&max=%d&since=%d&w=%d&h=%d&rot=%d&until=%d", &q.Max, &q.Since, &q.Display.Width, &q.Display.Height, &q.Display.Rotation, &until)
		if err == nil {
			return until > 0 && q.Valid() && VisualCommand(q, until) == r.Command
		}
	}
	return false
}
