package main

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/jpeg"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/client"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

// All fixture control is confined to an owned virtual task in the test APK.
// Read the reported screen layout independently of the service's node boxes.
type snapRun struct {
	*probe
	ctx           context.Context
	start         startSummary
	display, task int
	layout        snapLayout
	obs           *protocol.Observation
}

type snapLayout struct {
	rotation, taps            int
	stage, card, title, group image.Rectangle
	edges                     [8]image.Rectangle
}

var layoutReport = regexp.MustCompile("SNAP_LAYOUT,([-0-9,]+)")

func parseSnapLayout(output string) (snapLayout, bool) {
	var l snapLayout
	m := layoutReport.FindStringSubmatch(output)
	if m == nil {
		return l, false
	}
	parts := strings.Split(m[1], ",")
	if len(parts) != 50 {
		return l, false
	}
	v := make([]int, len(parts))
	for i, part := range parts {
		n, err := strconv.Atoi(part)
		if err != nil || n < -65536 || n > 65536 {
			return l, false
		}
		v[i] = n
	}
	l.taps, l.rotation = v[0], v[1]
	boxes := []*image.Rectangle{&l.stage, &l.card, &l.title, &l.group}
	for i := range l.edges {
		boxes = append(boxes, &l.edges[i])
	}
	for i, b := range boxes {
		j := 2 + 4*i
		if v[j+2] <= 0 || v[j+3] <= 0 {
			return l, false
		}
		*b = image.Rect(v[j], v[j+1], v[j]+v[j+2], v[j+1]+v[j+3])
	}
	return l, true
}

func (s *snapRun) drive(mode string) *checkError {
	switch mode {
	case "decoration", "open", "report", "base", "move20", "move21", "price", "model", "order", "landscape", "reverse", "portraitLater":
	default:
		return failf("unsupported_scene")
	}
	if s.display <= 0 || s.task <= 0 {
		return failf("fixture_target_missing")
	}
	command := fmt.Sprintf("am broadcast --user current -a com.mobileuse.probe.SNAP_SCENE -p com.mobileuse.probe --ei display %d --ei task %d --es mode %s", s.display, s.task, mode)
	r, err := s.service.Shell(s.ctx, &protocol.ShellRequest{Reference: s.start.OperationID, Command: command, TimeoutSeconds: 6, HasTimeoutSeconds: true})
	if err != nil || r == nil || r.Result == nil || r.Result.Shell == nil || r.Result.Shell.Output == nil {
		return failf("fixture_driver_failed", field("scene", mode), field("code", clientErrorCode(err)))
	}
	sh := r.Result.Shell
	if sh.ExitCode == nil || *sh.ExitCode != 0 || !strings.Contains(*sh.Output, "result=170") {
		return failf("fixture_not_acknowledged", field("scene", mode))
	}
	if mode == "report" {
		l, ok := parseSnapLayout(*sh.Output)
		if !ok || l.taps != 0 {
			return failf("fixture_layout_or_counter")
		}
		s.layout = l
	}
	return nil
}

func snapFind(n *protocol.ReadNode, text string) *protocol.ReadNode {
	if n == nil {
		return nil
	}
	if slices.Contains(n.Label, text) {
		return n
	}
	for _, child := range n.Children {
		if found := snapFind(child, text); found != nil {
			return found
		}
	}
	return nil
}

func (s *snapRun) observe() *checkError {
	if err := s.drive("report"); err != nil {
		return err
	}
	out, err := s.service.Observe(s.ctx, &protocol.ObserveRequest{Reference: s.start.OperationID, Full: true})
	if err != nil || out == nil || out.Result == nil || out.Result.Observation == nil {
		return failf("fixture_observe_failed", field("code", clientErrorCode(err)))
	}
	o := out.Result.Observation
	if o.Screen == nil || o.Screen.DisplayID == nil || *o.Screen.DisplayID != s.display || o.Foreground == nil || o.Foreground.Package != controlledAppPackage || o.Foreground.TaskID == nil || *o.Foreground.TaskID != s.task {
		return failf("fixture_ownership_changed")
	}
	if o.Tree == nil || o.Tree.Full == nil || o.Tree.Full.View != protocol.ViewCompact || snapFind(o.Tree.Full.Root, "SNAP_SCENE") == nil {
		return failf("fixture_marker_missing")
	}
	if o.Screen.Rotation != s.layout.rotation || s.layout.stage.Dx() != o.Screen.Width || s.layout.stage.Dy() != o.Screen.Height {
		return failf("fixture_layout_mismatch")
	}
	s.obs = o
	return nil
}

func (s *snapRun) launch(scene string) *checkError {
	if s.start.Mode != "virtual" || s.appTarget != controlledAppPackage {
		return failf("requires_controlled_virtual_task")
	}
	opened, err := s.call(s.ctx, "app", map[string]any{"kind": "open", "reference": s.start.ObservationID, "target": map[string]any{"app": controlledAppPackage}})
	if err != nil {
		return err
	}
	a := opened.view.App
	if opened.result.IsError || resultOutcome(opened) != outcomeExecuted || a == nil || a.Kind != "open" || a.Package != controlledAppPackage || a.TaskID == nil || a.DisplayID == nil || a.Ownership != "owned" {
		return failf("fixture_open_not_owned", field("code", codeOf(opened.view)))
	}
	s.display, s.task = *a.DisplayID, *a.TaskID
	if failure := s.drive(scene); failure != nil {
		return failure
	}
	return nil
}
func (s *snapRun) open() *checkError {
	if err := s.launch("open"); err != nil {
		return err
	}
	if !snapPause(s.ctx, 1100*time.Millisecond) {
		return failf("fixture_cancelled")
	}
	if failure := s.observe(); failure != nil {
		return failure
	}
	if s.obs.Screen.Width >= s.obs.Screen.Height {
		return failf("portrait_expected")
	}
	s.reporter.pass("snap_fixture", "owned=true", "virtual=true", "counter=0", field("screen", fmt.Sprintf("%dx%d", s.obs.Screen.Width, s.obs.Screen.Height)))
	return nil
}

func snapPause(ctx context.Context, d time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}

func boxArray(r image.Rectangle) [4]int { return [4]int{r.Min.X, r.Min.Y, r.Max.X, r.Max.Y} }
func arrayBox(b [4]int) image.Rectangle { return image.Rect(b[0], b[1], b[2], b[3]) }
func (s *snapRun) screen() image.Rectangle {
	return image.Rect(0, 0, s.obs.Screen.Width, s.obs.Screen.Height)
}

type snapMark struct{ x, y, color int }

var snapPalette = [][3]int{{255, 0, 0}, {0, 255, 0}, {0, 0, 255}, {255, 255, 0}, {255, 0, 255}, {0, 0, 0}}

// Compare the mean RGB of the central 3x3 sample with the known fixture
// palette. Never write source bytes, positions, refs or labels to the report.
func checkSnapMarks(raw []byte, box image.Rectangle, marks []snapMark) *checkError {
	img, err := jpeg.Decode(bytes.NewReader(raw))
	if err != nil || box.Empty() {
		return failf("fixture_jpeg_invalid")
	}
	w, h := expectedImageSize(box.Dx(), box.Dy(), imageMaxLongSide)
	if img.Bounds().Dx() != w || img.Bounds().Dy() != h {
		return failf("fixture_pixel_size")
	}
	for k, m := range marks {
		x, y := (m.x-box.Min.X)*w/box.Dx(), (m.y-box.Min.Y)*h/box.Dy()
		if x < 1 || y < 1 || x >= w-1 || y >= h-1 {
			return failf("fixture_mark_outside")
		}
		var sum [3]int
		for j := y - 1; j <= y+1; j++ {
			for i := x - 1; i <= x+1; i++ {
				r, g, b, _ := img.At(i, j).RGBA()
				sum[0] += int(r >> 8)
				sum[1] += int(g >> 8)
				sum[2] += int(b >> 8)
			}
		}
		best, score := -1, 1<<30
		for i, p := range snapPalette {
			dist := 0
			for c := range 3 {
				d := sum[c] - 9*p[c]
				dist += d * d
			}
			if dist < score {
				best, score = i, dist
			}
		}
		if best != m.color {
			return failf("fixture_color_mismatch", field("marker", strconv.Itoa(k)))
		}
	}
	return nil
}

func (s *snapRun) shot(name string, args map[string]any, box image.Rectangle, marks []snapMark, code string) (string, *checkError) {
	if _, set := args["reference"]; !set {
		args["reference"] = s.obs.ID
	}
	started := time.Now()
	out, failure := s.call(s.ctx, "snap", args)
	elapsed := time.Since(started).Milliseconds()
	if failure != nil {
		return "", failf(failure.reason, field("case", name))
	}
	fields := []string{field("ms", strconv.FormatInt(elapsed, 10))}
	if code != "" {
		if !out.result.IsError || codeOf(out.view) != code || out.view.Image != nil || len(out.images) != 0 {
			return "", failf("unexpected_rejection", field("case", name), field("code", codeOf(out.view)))
		}
		s.reporter.pass(name, append(fields, field("expected", code), "images=0")...)
		return out.view.OperationID, nil
	}
	if out.result.IsError {
		return "", failf("unexpected_snap_error", field("case", name), field("code", codeOf(out.view)))
	}
	m := out.view.Image
	if m.Screen.DisplayID == nil || *m.Screen.DisplayID != s.display || m.Screen.Rotation != s.layout.rotation || m.Screen.Width != s.layout.stage.Dx() || m.Screen.Height != s.layout.stage.Dy() {
		return "", failf("snap_screen_mismatch", field("case", name))
	}
	if m.Crop != nil && *m.Crop != boxArray(box) {
		return "", failf("fixture_crop_mismatch", field("case", name))
	}
	data := out.images[0].Data
	if err := checkSnapMarks(data, box, marks); err != nil {
		err.fields = append(err.fields, field("case", name))
		return "", err
	}
	s.reporter.pass(name, append(fields, field("bytes", strconv.Itoa(len(data))), "images=1")...)
	return out.view.OperationID, nil
}

func (s *snapRun) bandMarks(box image.Rectangle) []snapMark {
	stage := s.layout.stage
	var marks []snapMark
	for i, k := range []int{10, 35, 50, 65, 90} {
		pt := stage.Min.Add(image.Pt(stage.Dx()*8/10, stage.Dy()*k/100))
		if pt.In(box) {
			marks = append(marks, snapMark{pt.X, pt.Y, i})
		}
	}
	return marks
}

func (s *snapRun) cardBox() image.Rectangle {
	c := s.layout.card
	return image.Rect(c.Min.X+20, c.Min.Y, c.Min.X+420, c.Min.Y+200).Union(s.layout.title)
}

func (s *snapRun) cardMarks() []snapMark {
	x, y := s.layout.card.Min.X, s.layout.card.Min.Y
	return []snapMark{{x + 10, y + 50, 1}, {x + 35, y + 12, 0}, {x + 403, y + 12, 1}, {x + 35, y + 188, 2}, {x + 403, y + 188, 3}}
}

func (s *snapRun) nodes(card *protocol.ReadNode) *checkError {
	if card.Role != protocol.RoleButton || len(card.Children) != 0 || !slices.Contains(card.Label, "¥3999") || !slices.Contains(card.Label, "12345") {
		return failf("card_not_folded", field("role", string(card.Role)), field("children", strconv.Itoa(len(card.Children))))
	}
	group := snapFind(s.obs.Tree.Full.Root, "SNAP_GROUP")
	if group == nil || len(group.Children) == 0 {
		return failf("group_children_missing")
	}
	if _, err := s.shot("A_full", map[string]any{}, s.screen(), s.bandMarks(s.screen()), ""); err != nil {
		return err
	}
	args := map[string]any{"node": card.Ref}
	p, err := s.shot("A_card", args, s.cardBox(), s.cardMarks(), "")
	if err != nil {
		return err
	}
	status := statusResultOf(s.service.Status(s.ctx, p))
	if status == nil || status.Image != nil || status.OperationState != operationFinished {
		return failf("snap_status_replay")
	}
	res, e := s.service.Inspect(s.ctx, &protocol.InspectRequest{Reference: s.obs.ID, Ref: card.Ref})
	if e != nil || res == nil || res.Result == nil || res.Result.Inspection == nil {
		return failf("fixture_inspect_failed")
	}
	inspection := res.Result.Inspection
	if inspection.ObservationID != s.obs.ID || inspection.Scope != "ref" || len(inspection.Blocks) != 1 ||
		inspection.Blocks[0].Root == nil || inspection.Blocks[0].Root.Ref != card.Ref {
		return failf("fixture_inspect_failed")
	}
	detail := inspection.Blocks[0].Root
	title := snapFind(detail, "iPhone 15 Pro")
	if title == nil || title.Ref == card.Ref || detail.Bounds.Kind != protocol.GeometryKnown || detail.Bounds.Rect.Width() != 400 || detail.Bounds.Rect.Height() != 200 {
		return failf("fixture_detail_geometry")
	}
	if _, err := s.shot("A_after_inspect", args, s.cardBox(), s.cardMarks(), ""); err != nil {
		return err
	}
	if _, err := s.shot("A_detailed", map[string]any{"node": title.Ref}, s.layout.title, s.cardMarks()[:1], ""); err != nil {
		return err
	}
	g := s.layout.group
	if _, err := s.shot("A_group", map[string]any{"node": group.Ref}, g, []snapMark{{g.Max.X - 30, g.Max.Y - 30, 2}}, ""); err != nil {
		return err
	}
	return nil
}

func (s *snapRun) edges() *checkError {
	for i, r := range s.layout.edges {
		node := snapFind(s.obs.Tree.Full.Root, fmt.Sprintf("SNAP_EDGE_%d", i))
		if node == nil {
			return failf("edge_node_missing", field("index", strconv.Itoa(i)))
		}
		box := r.Intersect(s.screen())
		if box.Empty() || box == r {
			return failf("edge_not_clipped")
		}
		var marks []snapMark
		for k := range 4 {
			x, y := r.Min.X+80*(k%2), r.Min.Y+80*(k/2)
			part := image.Rect(x, y, x+80, y+80).Intersect(box)
			if part.Empty() {
				return failf("edge_marker_missing")
			}
			marks = append(marks, snapMark{(part.Min.X + part.Max.X) / 2, (part.Min.Y + part.Max.Y) / 2, k})
		}
		if _, err := s.shot(fmt.Sprintf("B_node_%d", i), map[string]any{"node": node.Ref}, box, marks, ""); err != nil {
			return err
		}
		if _, err := s.shot(fmt.Sprintf("B_rect_%d", i), map[string]any{"region": boxArray(box)}, box, marks, ""); err != nil {
			return err
		}
	}
	bad := boxArray(s.screen())
	bad[2]++
	_, err := s.shot("B_outside", map[string]any{"region": bad}, image.Rectangle{}, nil, protocol.CodeInvalidCoordinates)
	return err
}

func (s *snapRun) bands(name, reference string) *checkError {
	for _, band := range []string{"top", "middle", "bottom"} {
		r := arrayBox(snapBand(band, s.layout.stage.Dx(), s.layout.stage.Dy()))
		if _, err := s.shot("C_"+name+"_"+band, map[string]any{"reference": reference, "region": band}, r, s.bandMarks(r), ""); err != nil {
			return err
		}
	}
	return nil
}

func (s *snapRun) rotation() *checkError {
	if err := s.bands("portrait", s.obs.ID); err != nil {
		return err
	}
	if err := s.drive("landscape"); err != nil {
		return err
	}
	snapPause(s.ctx, 1400*time.Millisecond)
	if err := s.observe(); err != nil {
		return err
	}
	if s.obs.Screen.Width <= s.obs.Screen.Height {
		return failf("landscape_expected")
	}
	if err := s.bands("landscape", s.obs.ID); err != nil {
		return err
	}
	prev, rotation := s.screen(), s.layout.rotation
	if err := s.drive("reverse"); err != nil {
		return err
	}
	snapPause(s.ctx, 1400*time.Millisecond)
	if err := s.drive("report"); err != nil {
		return err
	}
	if rotation^s.layout.rotation != 2 || prev.Size() != s.layout.stage.Size() {
		return failf("reverse_landscape_expected")
	}
	if _, err := s.shot("C_stale", map[string]any{"region": "middle"}, image.Rectangle{}, nil, protocol.CodeStaleScreen); err != nil {
		return err
	}
	if err := s.bands("live_p", s.start.OperationID); err != nil {
		return err
	}
	if err := s.observe(); err != nil {
		return err
	}
	return s.bands("fresh_o", s.obs.ID)
}

func (s *snapRun) strict(card *protocol.ReadNode) *checkError {
	base := s.cardBox()
	args := map[string]any{"node": card.Ref, "strict": true}
	if _, err := s.shot("D_static", args, base, s.cardMarks(), ""); err != nil {
		return err
	}
	for _, tc := range []struct {
		mode   string
		dx     int
		reject bool
	}{
		{"move20", 20, false}, {"move21", 21, true}, {"price", 0, false}, {"model", 0, true}, {"order", 0, true},
	} {
		if err := s.drive(tc.mode); err != nil {
			return err
		}
		snapPause(s.ctx, 200*time.Millisecond)
		if err := s.drive("report"); err != nil {
			return err
		}
		if s.cardBox() != base.Add(image.Pt(tc.dx, 0)) {
			return failf("fixture_movement_mismatch", field("scene", tc.mode))
		}
		code := ""
		if tc.reject {
			code = protocol.CodeTargetChanged
		}
		marks := s.cardMarks()
		if tc.dx != 0 {
			marks = []snapMark{{base.Min.X + 8, base.Min.Y + 50, 5}, s.cardMarks()[0], s.cardMarks()[1], s.cardMarks()[3]}
		}
		if _, err := s.shot("D_"+tc.mode, args, base, marks, code); err != nil {
			return err
		}
		if tc.mode == "move21" {
			if _, err := s.shot("D_position", map[string]any{"node": card.Ref}, base, marks, ""); err != nil {
				return err
			}
		}
	}
	if err := s.drive("base"); err != nil {
		return err
	}
	snapPause(s.ctx, 200*time.Millisecond)
	return s.drive("report")
}

func (s *snapRun) crossEntry(card *protocol.ReadNode) *checkError {
	box := s.cardBox()
	started := time.Now()
	r, e := s.service.Snap(s.ctx, &protocol.SnapRequest{Reference: s.obs.ID, Node: &card.Ref, Strict: new(true)})
	elapsed := time.Since(started).Milliseconds()
	if e != nil || r == nil || r.Image == nil || r.Image.Crop == nil || r.Result.Image == nil || r.Result.Image.Base64 != "" || r.Result.Image.Crop == nil || *r.Result.Image.Crop != *r.Image.Crop {
		return failf("snap_http_invalid", field("code", clientErrorCode(e)))
	}
	b := r.Image.Crop
	if [4]int{b.Left, b.Top, b.Right, b.Bottom} != boxArray(box) {
		return failf("snap_http_crop")
	}
	if err := checkSnapMarks(r.Image.Data, box, s.cardMarks()); err != nil {
		return err
	}
	s.reporter.pass("E_http", field("ms", strconv.FormatInt(elapsed, 10)), field("bytes", strconv.Itoa(len(r.Image.Data))), "images=1")
	if _, err := s.shot("E_"+s.mode(), map[string]any{"node": card.Ref, "strict": true}, box, s.cardMarks(), ""); err != nil {
		return err
	}
	status := statusResultOf(s.service.Status(s.ctx, s.obs.ID))
	if status == nil || status.ObservationState != "ready" {
		return failf("snap_consumed_observation")
	}
	return nil
}

// Warm each mode once. Interleave the five requests, sampling just the
// transport and service time. Report rounded microseconds and byte sizes.
func (s *snapRun) measure(card *protocol.ReadNode) *checkError {
	box := s.cardBox()
	groups := []struct {
		name     string
		args     map[string]any
		us, size []int
	}{
		{"full", map[string]any{}, nil, nil},
		{"node", map[string]any{"node": card.Ref}, nil, nil},
		{"strict", map[string]any{"node": card.Ref, "strict": true}, nil, nil},
		{"rect", map[string]any{"region": boxArray(box)}, nil, nil},
		{"band", map[string]any{"region": "middle"}, nil, nil},
	}
	for round := 0; round <= 20; round++ {
		for i := range groups {
			g := &groups[(round+i)%len(groups)]
			g.args["reference"] = s.obs.ID
			started := time.Now()
			out, failure := s.call(s.ctx, "snap", g.args)
			elapsed := int(time.Since(started).Microseconds())
			if failure != nil {
				return failure
			}
			if out.result.IsError {
				return failf("sample_failed", field("case", g.name), field("code", codeOf(out.view)))
			}
			if _, node := g.args["node"]; node && *out.view.Image.Crop != boxArray(box) {
				return failf("sample_crop_mismatch")
			}
			if round != 0 {
				g.us = append(g.us, elapsed)
				g.size = append(g.size, len(out.images[0].Data))
			}
		}
	}
	for _, g := range groups {
		slices.Sort(g.us)
		slices.Sort(g.size)
		s.reporter.pass("sample_"+g.name, "samples=20", "success=20", field("p50_us", strconv.Itoa(g.us[9])), field("p95_us", strconv.Itoa(g.us[18])), field("p50_bytes", strconv.Itoa(g.size[9])), field("p95_bytes", strconv.Itoa(g.size[18])))
	}
	return nil
}

func (s *snapRun) waitPhase(id, phase string) bool {
	until := time.Now().Add(1500 * time.Millisecond)
	for time.Now().Before(until) {
		r := statusResultOf(s.service.Status(s.ctx, id))
		if r != nil && r.OperationState == operationRunning && r.Phase == phase {
			return true
		}
		if !snapPause(s.ctx, 40*time.Millisecond) {
			return false
		}
	}
	return false
}

// Caller-supplied Ps let status prove real overlap before cancellation or
// revocation. Every waiter is joined even on a failed assertion.
func (s *snapRun) queue(mode string) *checkError {
	waitID, e := client.NewOperationID()
	if e != nil {
		return failf("operation_id_invalid")
	}
	readID, e := client.NewOperationID()
	if e != nil {
		return failf("operation_id_invalid")
	}
	if mode == "rotate" {
		if err := s.drive("portraitLater"); err != nil {
			return err
		}
	}
	started := time.Now()
	held := make(chan *protocol.Result, 1)
	ref := s.obs.ID
	go func() {
		held <- statusResultOf(s.service.Observe(s.ctx, &protocol.ObserveRequest{Reference: ref, Full: true, WaitMS: 3200}, client.WithOperationID(waitID)))
	}()
	if !s.waitPhase(waitID, "wait") {
		<-held
		return failf("observe_overlap_missing")
	}
	ctx, cancel := context.WithCancel(s.ctx)
	defer cancel()
	done := make(chan *protocol.Result, 1)
	go func() {
		done <- statusResultOf(s.service.Snap(ctx, &protocol.SnapRequest{Reference: ref, Region: &protocol.SnapRegion{Preset: "middle"}}, client.WithOperationID(readID)))
	}()
	if !s.waitPhase(readID, "queued") {
		cancel()
		<-done
		<-held
		return failf("queue_overlap_missing")
	}
	ended := true
	if mode == "cancel" {
		cancel()
	}
	if mode == "stop" {
		ended = s.endCheck(s.ctx, s.start.OperationID)
		s.sessionClosed = true
	}
	r, holder := <-done, <-held
	status, failure := pollOperationClosed(s.ctx, s.service, readID)
	if !ended || failure != nil || status == nil || status.Image != nil || r != nil && r.Image != nil {
		return failf("queued_image_or_open_operation")
	}
	if mode != "stop" && (holder == nil || holder.Error != nil || holder.Observation == nil) {
		return failf("observe_holder_failed")
	}
	switch mode {
	case "rotate":
		if r == nil || protocolErrorCode(r.Error) != protocol.CodeStaleScreen {
			return failf("queued_rotation_failed", field("code", protocolErrorCode(status.Error)))
		}
	case "cancel":
		if status.Phase != "cancelled" || status.Error != nil {
			return failf("queued_cancel_failed", field("phase", status.Phase), field("code", protocolErrorCode(status.Error)))
		}
	case "stop":
		if protocolErrorCode(status.Error) != protocol.CodeStopped {
			return failf("queued_stop_failed", field("code", protocolErrorCode(status.Error)))
		}
	}
	s.reporter.pass("F_"+mode, field("ms", strconv.FormatInt(time.Since(started).Milliseconds(), 10)), "queued=true", "images=0", field("phase", status.Phase))
	if mode != "stop" {
		if err := s.observe(); err != nil {
			return err
		}
		if mode == "rotate" && s.screen().Dx() >= s.screen().Dy() {
			return failf("queued_rotation_not_observed")
		}
	}
	return nil
}

func (s *snapRun) check() *checkError {
	if err := s.open(); err != nil {
		return err
	}
	card := snapFind(s.obs.Tree.Full.Root, "iPhone 15 Pro")
	if card == nil {
		return failf("fixture_card_missing")
	}
	if err := s.nodes(card); err != nil {
		return err
	}
	if err := s.edges(); err != nil {
		return err
	}
	if err := s.strict(card); err != nil {
		return err
	}
	if err := s.crossEntry(card); err != nil {
		return err
	}
	if s.mode() == resultModeBoth {
		if err := s.measure(card); err != nil {
			return err
		}
	}
	if err := s.rotation(); err != nil {
		return err
	}
	for _, mode := range []string{"rotate", "cancel", "stop"} {
		if err := s.queue(mode); err != nil {
			return err
		}
	}
	s.waitCleanupSettled(s.ctx, 12*time.Second)
	last := statusResultOf(s.service.Status(s.ctx, s.start.OperationID))
	if last == nil || last.Cleanup == nil || last.Cleanup.State != protocol.CleanupComplete || last.Session == nil || last.Session.State != sessionEnded {
		return failf("fixture_cleanup_unconfirmed")
	}
	s.reporter.pass("snap_cleanup", "state=complete", "counter=0")
	return nil
}
