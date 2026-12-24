package httpapi

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/client"
	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/engine"
	"github.com/malyjacob/mobile-use-vnext/internal/observation"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func TestCompactButtonAndInspectHTTP(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, _ := newSnapHTTPServer(t)
		defer s.engine.Shutdown(t.Context())
		request := httptest.NewRequest(http.MethodPost, "/api/start", strings.NewReader("{}"))
		request.Header.Set("Authorization", "Bearer "+appTestToken)
		request.Header.Set(OperationHeader, "Pstart")
		request.Header.Set(ContractHeader, "64")
		old := httptest.NewRecorder()
		s.Handler().ServeHTTP(old, request)
		if r := decodeAppResult(t, old); old.Code != http.StatusConflict || r.Error == nil || r.Error.Code != protocol.CodeContractMismatch {
			t.Fatal("old compact contract was not rejected")
		}

		w := doAppRequest(t, s, http.MethodPost, "/api/start", "{}", true)
		o := decodeAppResult(t, w).Observation
		if w.Code != http.StatusOK || o == nil || o.Tree == nil || o.Tree.Full == nil {
			t.Fatalf("start without a full tree, HTTP %d", w.Code)
		}
		root := o.Tree.Full.Root
		if root.Bounds.Kind != protocol.GeometryKnown || len(root.Children) != 1 {
			t.Fatal("expected a screen rectangle and one control")
		}
		button := root.Children[0]
		if button.Role != protocol.RoleButton || button.Bounds.Kind != protocol.GeometryHidden || strings.Count(w.Body.String(), `"bounds":`) != 1 {
			t.Fatal("compact must omit the button's known rectangle")
		}
		body := fmt.Sprintf(`{"reference":%q,"ref":%q}`, o.ID, button.Ref)
		detail := doAppRequest(t, s, http.MethodPost, "/api/inspect", body, true)
		view := decodeAppResult(t, detail).Inspection
		want := protocol.KnownBounds(protocol.Bounds{Left: 20, Top: 30, Right: 110, Bottom: 60})
		if detail.Code != http.StatusOK || view == nil || view.Blocks[0].Root == nil || !view.Blocks[0].Root.Bounds.Equal(want) {
			t.Fatal("detailed view lost the button rectangle")
		}
	})
}

func (p snapHTTPProjector) CandidateAgainst(prev *engine.Projection, c *device.Capture) (*engine.Projection, func(), error) {
	snap, commit, err := p.b.CandidateAgainst(&observation.Snapshot{
		Tree: prev.Tree, Capture: prev.Capture, Source: prev.Source, ContextSource: prev.ContextSource,
	}, c)
	if err != nil {
		return nil, nil, err
	}
	return &engine.Projection{Tree: snap.Tree, Capture: snap.Capture, Source: snap.Source, ContextSource: snap.ContextSource}, commit, nil
}

type compactHTTPDiffer struct{}

func (compactHTTPDiffer) Diff(baseID string, base, current *protocol.ReadTree) (*protocol.ReadDelta, error) {
	return observation.ReadDiff(baseID, base, current)
}

type compactHTTPDevice struct {
	*snapHTTPDevice
	stage int
}

// Each capture supplies fresh evidence. Two stages append the same group
// with different selection states. The last stage removes the corner target
// from the original card to exercise an explicit empty child list.
func (d *compactHTTPDevice) Capture(_ context.Context, display device.Display) (device.Capture, error) {
	frame := device.Capture{Display: display, CapturedAt: time.Now(), Foreground: device.Foreground{State: device.ForegroundPresent, Package: "test"}}
	add := func(parent int, class, label, resource string, tap bool, x, y, w, h int) int {
		id := len(frame.Nodes)
		node := device.RawNode{
			Parent: parent, Index: id, DisplayID: display.ID, Visible: true, Package: "test", ClassName: class,
			HasEnabled: true, Enabled: true, HasChecked: true, HasPassword: true, HasSelected: true, HasFocused: true,
			HasClickable: true, Clickable: tap, TextSet: label != "", Text: label, ResourceSet: resource != "", ResourceID: resource,
			Bounds: device.Rect{Left: x, Top: y, Right: x + w, Bottom: y + h},
		}
		node.RawBounds = node.Bounds
		if parent >= 0 {
			node.Depth = frame.Nodes[parent].Depth + 1
			frame.Nodes[parent].Children = append(frame.Nodes[parent].Children, id)
		}
		frame.Nodes = append(frame.Nodes, node)
		return id
	}
	const view = "android.view.View"
	const text = "android.widget.TextView"
	root := add(-1, view, "", "", false, 0, 0, 400, 800)
	card := add(root, view, "", "", true, 10, 10, 180, 260)
	add(card, "android.widget.ImageView", "", "", false, 10, 10, 180, 180)
	add(card, text, "精选", "", false, 20, 20, 100, 32)
	if d.stage != 3 {
		add(card, view, "", "", true, 150, 150, 32, 32)
	}
	add(card, text, "城市漫步", "", false, 10, 200, 180, 60)
	outer := add(root, view, "", "test:id/outer", true, 210, 10, 180, 140)
	inner := add(outer, view, "", "test:id/inner", true, 220, 20, 160, 120)
	add(inner, text, "标题", "", false, 230, 30, 140, 40)
	add(inner, view, "操作", "", true, 230, 80, 140, 40)
	numeric := add(root, view, "", "test:id/number", true, 210, 160, 180, 100)
	add(numeric, text, "28", "", false, 220, 180, 160, 60)
	for i := range 10 {
		row := add(root, view, fmt.Sprintf("固定条目%d", i), "", true, 10, 280+i*40, 380, 36)
		frame.Nodes[row].Selected = i == 0 && d.stage == 1
	}
	if d.stage == 1 || d.stage == 2 {
		group := add(root, view, "更多", "", true, 10, 690, 380, 90)
		add(group, view, "子操作", "", true, 20, 700, 360, 70)
	}
	return frame, nil
}

// In-memory transport lets the real client and routes share the synthetic
// engine clock without opening a socket in a synctest bubble.
type compactTransport struct{ http.Handler }

func (tr compactTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	defer r.Body.Close()
	w := httptest.NewRecorder()
	tr.ServeHTTP(w, r)
	return w.Result(), nil
}

func TestCompactPresentationHTTP(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := &compactHTTPDevice{snapHTTPDevice: &snapHTTPDevice{deliveryDevice: &deliveryDevice{}}}
		s := newPrimaryHTTPServer(t, d, compactHTTPDiffer{})
		defer s.engine.Shutdown(t.Context())
		c, err := client.New(client.Config{BaseURL: "http://fixture", AgentToken: appTestToken,
			HTTPClient: &http.Client{Transport: compactTransport{s.Handler()}}})
		if err != nil {
			t.Fatal(err)
		}
		start, err := c.Start(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		first := start.Result.Observation
		if first == nil || first.Tree == nil || first.Tree.Full == nil || len(first.Tree.Full.Root.Children) != 13 {
			t.Fatal("missing compact full or unexpected top-level structure")
		}
		rows := first.Tree.Full.Root.Children
		card, outer, numeric := rows[0], rows[1], rows[2]
		if card.Role != protocol.RoleButton || !slices.Equal(card.Label, []string{"精选", "城市漫步"}) || len(card.Children) != 1 {
			t.Fatal("card title or corner target missing")
		}
		corner := card.Children[0]
		if corner.Ref == card.Ref || len(corner.Label) != 0 || corner.Role != protocol.RoleView {
			t.Fatal("corner target inherited the card")
		}
		for _, node := range []*protocol.ReadNode{card, corner} {
			if node.TapConfidence != protocol.TapNative || !slices.Equal(node.Actions, []protocol.Action{protocol.ActionTap}) || node.Bounds.Kind != protocol.GeometryHidden {
				t.Fatal("tap evidence changed in transit")
			}
		}
		if outer.Resource == nil || *outer.Resource != "outer" || len(outer.Children) != 1 || outer.Children[0].Resource != nil || len(outer.Children[0].Children) != 2 ||
			numeric.Resource == nil || *numeric.Resource != "number" || numeric.Role != protocol.RoleButton || !slices.Equal(numeric.Label, []string{"28"}) {
			t.Fatal("resource omission crossed an interaction boundary or lost a numeric hint")
		}
		inspect, err := c.Inspect(t.Context(), &protocol.InspectRequest{Reference: first.ID, Ref: card.Ref})
		if err != nil {
			t.Fatal(err)
		}
		detail := inspect.Result.Inspection
		if detail == nil || detail.ObservationID != first.ID || detail.Blocks[0].Root == nil || detail.Blocks[0].Root.Role != protocol.RoleView ||
			len(detail.Blocks[0].Root.Children) != 4 || detail.Blocks[0].Root.Children[2].Ref != corner.Ref ||
			!slices.Equal(detail.Blocks[0].Root.Children[3].Label, []string{"城市漫步"}) || detail.Blocks[0].Root.Children[3].Bounds.Kind != protocol.GeometryKnown {
			t.Fatal("original card evidence missing from inspect")
		}
		lookup, err := c.Inspect(t.Context(), &protocol.InspectRequest{Reference: first.ID, Target: &protocol.QueryTarget{Text: "城市漫步", Match: "exact", Role: "button", Action: "tap"}, State: &protocol.QueryState{Enabled: new(true)}})
		if err != nil {
			t.Fatal(err)
		}
		if lookup.Result.Inspection == nil {
			t.Fatal("inspect query result missing")
		}
		hits := lookup.Result.Inspection.Blocks
		if len(hits) != 1 || hits[0].Root.Ref != card.Ref || !slices.Equal(hits[0].Marks[0].Hit, []string{detail.Blocks[0].Root.Children[3].Ref}) {
			t.Fatal("lookup lost the compact object or its original text source")
		}
		current := first.ID
		for stage := range 4 {
			d.stage = stage
			reply, err := c.Observe(t.Context(), &protocol.ObserveRequest{Reference: current})
			if err != nil {
				t.Fatal(err)
			}
			o := reply.Result.Observation
			if o == nil || o.ID == current || o.Tree == nil || o.Tree.Delta == nil || o.Tree.Delta.Base != first.ID {
				t.Fatalf("stage %d missing new observation or expected full base", stage)
			}
			current = o.ID
			delta := o.Tree.Delta
			restored, err := observation.ReadApply(first.Tree.Full, delta)
			if err != nil {
				t.Fatal(err)
			}
			if stage == 0 {
				if !delta.IsEmpty() || !observation.ReadEqual(first.Tree.Full, restored) {
					t.Fatal("unchanged capture was not an empty delta")
				}
				continue
			}
			if stage == 3 {
				list := delta.Children[card.Ref]
				now := restored.Root.Children[0]
				if list == nil || len(list) != 0 || now.Ref != card.Ref || now.Role != protocol.RoleButton || len(now.Children) != 0 || !slices.Equal(now.Label, card.Label) {
					t.Fatal("explicit clear lost or applied against the prior delta")
				}
				continue
			}
			changes := delta.Children[first.Tree.Full.Root.Ref]
			if len(delta.Children) != 1 || len(changes) != 2 || !changes[0].Rest || len(changes[0].Except) != 0 || changes[1].Node == nil || len(changes[1].Children) != 1 {
				t.Fatalf("stage %d missing rest and nested append", stage)
			}
			if stage == 1 && (len(delta.Updates) != 1 || delta.Updates[0].Ref != rows[3].Ref) || stage == 2 && len(delta.Updates) != 0 {
				t.Fatalf("stage %d update does not refer to original full", stage)
			}
			items := restored.Root.Children
			if len(items) != 14 || items[3].Selected == nil || *items[3].Selected != (stage == 1) || len(items[13].Children) != 1 ||
				!slices.Equal(items[13].Children[0].Label, []string{"子操作"}) || rows[3].Selected == nil || *rows[3].Selected {
				t.Fatalf("stage %d lost the child or stacked observations", stage)
			}
		}
	})
}
