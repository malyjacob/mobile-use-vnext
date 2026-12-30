package observation

import (
	"slices"
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func TestPlaceholderResourceWideCoverageAndRawKey(t *testing.T) {
	for _, tc := range []struct {
		id   string
		omit bool
	}{
		{"obfuscated", true},
		{"id/OBFUSCATED", true},
		{"com.xingin.xhs:id/0_resource_name_obfuscated", true},
		{"0_resource_name_obfuscated", true},
		{"id/0_RESOURCE_NAME_OBFUSCATED", true},
		{"app:id/obfuscated_title", true},
		{"app:id/my_ObFuScAtEd_btn", true},
		{"com.obfuscated.app:id/normal_btn", false},
		{"obfuſcated", false},
		{"app:id/btn_ok", false},
	} {
		t.Run(tc.id, func(t *testing.T) {
			c := decorationFrame(nil)
			c.Nodes[1].ResourceID = tc.id
			s := buildOne(t, NewBuilder(), c)
			r := &s.Capture.Nodes[1]
			n := s.Tree.Root.Children[0]
			if r.ResourceID != tc.id {
				t.Fatalf("raw ResourceID mutated: got %q want %q", r.ResourceID, tc.id)
			}
			if (n.Resource == nil) != tc.omit {
				t.Fatalf("public Resource=%v, want omit=%t", n.Resource, tc.omit)
			}
			if publicSignature(r, n.Role).hasRes == tc.omit {
				t.Fatalf("publicSignature.hasRes=%t, want omit=%t", publicSignature(r, n.Role).hasRes, tc.omit)
			}
			rawKey := signature(r, n.Role)
			if rawKey.hasRes == tc.omit || (tc.omit && rawKey.resource != "") || (!tc.omit && rawKey.resource != tc.id) {
				t.Fatalf("raw signature=%+v, want omit=%t", rawKey, tc.omit)
			}
		})
	}
}

func TestPlaceholderResourceDecorationFolding(t *testing.T) {
	for _, id := range []string{"com.xingin.xhs:id/0_resource_name_obfuscated", "app:id/obfuscated_watermark"} {
		t.Run(id, func(t *testing.T) {
			c := decorationFrame(slices.Repeat([]string{"水印"}, 10))
			for i := 1; i <= 10; i++ {
				c.Nodes[i] = withRes(c.Nodes[i], id)
			}
			s := buildOne(t, NewBuilder(), c)
			if len(s.DecorationSource) != 1 {
				t.Fatalf("expected 1 folded decoration with placeholder %q, got %d", id, len(s.DecorationSource))
			}
		})
	}
}

func TestPlaceholderResourceContinuityBlocksCrossPageReuse(t *testing.T) {
	const placeholder = "com.xingin.xhs:id/0_resource_name_obfuscated"

	t.Run("unlabeled button under different parents does not global-reuse ref", func(t *testing.T) {
		b := NewBuilder()
		mk := func(parentText string) *device.Capture {
			c := newCap(1080, 2400)
			root := c.root()
			p := c.add(root, withPkg(withText(withClass(visible(rect(0, 0, 1080, 1200)), "android.widget.FrameLayout"), parentText), "com.xingin.xhs"))
			c.add(p, withPkg(withRes(clickable(withClass(visible(rect(100, 100, 220, 220)), "android.widget.ImageView")), placeholder), "com.xingin.xhs"))
			return c.capture()
		}
		first := buildOne(t, b, mk("首页"))
		second := buildOne(t, b, mk("搜索页"))
		oldBtnRef := first.Tree.Root.Children[0].Children[0].Ref
		newBtnRef := second.Tree.Root.Children[0].Children[0].Ref
		if oldBtnRef == newBtnRef {
			t.Fatalf("placeholder resource caused cross-parent ref reuse: %s", newBtnRef)
		}
	})

	t.Run("label change under anchored parent does not fallback via sourceResource", func(t *testing.T) {
		b := NewBuilder()
		mk := func(label string) *device.Capture {
			c := newCap(1080, 2400)
			root := c.root()
			p := c.add(root, withPkg(withRes(withClass(visible(rect(0, 0, 1080, 400)), "android.widget.LinearLayout"), "com.xingin.xhs:id/real_bar"), "com.xingin.xhs"))
			c.add(p, withPkg(withRes(withText(clickable(withClass(visible(rect(40, 40, 300, 140)), "android.widget.TextView")), label), placeholder), "com.xingin.xhs"))
			return c.capture()
		}
		first := buildOne(t, b, mk("关注"))
		second := buildOne(t, b, mk("市集"))
		oldRef := first.Tree.Root.Children[0].Children[0].Ref
		newRef := second.Tree.Root.Children[0].Children[0].Ref
		if oldRef == newRef {
			t.Fatalf("placeholder resource caused sourceResource label-change reuse: %s", newRef)
		}
	})

	t.Run("anchorless editable input under different parents does not global-reuse ref", func(t *testing.T) {
		b := NewBuilder()
		mk := func(parentText string) *device.Capture {
			c := newCap(1080, 2400)
			root := c.root()
			p := c.add(root, withPkg(withText(withClass(visible(rect(0, 0, 1080, 600)), "android.widget.FrameLayout"), parentText), "com.xingin.xhs"))
			c.add(p, withPkg(withRes(editable(withClass(visible(rect(40, 40, 900, 140)), "android.widget.EditText")), placeholder), "com.xingin.xhs"))
			return c.capture()
		}
		first := buildOne(t, b, mk("评论弹窗"))
		second := buildOne(t, b, mk("搜索弹窗"))
		oldRef := first.Tree.Root.Children[0].Children[0].Ref
		newRef := second.Tree.Root.Children[0].Children[0].Ref
		if oldRef == newRef {
			t.Fatalf("placeholder resource caused cross-parent input ref reuse: %s", newRef)
		}
	})

	t.Run("history recovery does not treat placeholder as interactive resource anchor", func(t *testing.T) {
		taskID := 42
		fg := device.Foreground{State: device.ForegroundPresent, Package: "com.xingin.xhs", TaskID: &taskID}
		mk := func(showBtn bool) *device.Capture {
			c := newCap(1080, 2400)
			root := c.root()
			p := c.add(root, withPkg(withText(withClass(visible(rect(0, 0, 1080, 1200)), "android.widget.FrameLayout"), "面板"), "com.xingin.xhs"))
			if showBtn {
				c.add(p, withPkg(withRes(withText(clickable(withClass(visible(rect(40, 40, 260, 140)), "android.widget.Button")), "收藏"), placeholder), "com.xingin.xhs"))
			}
			cap := c.capture()
			cap.Foreground = fg
			return cap
		}
		b := NewBuilder()
		h := buildOne(t, b, mk(true))
		buildOne(t, b, mk(false))
		cur, _, err := b.CandidateWithHistory(t.Context(), mk(true), []*Snapshot{h})
		if err != nil {
			t.Fatal(err)
		}
		oldRef := h.Tree.Root.Children[0].Children[0].Ref
		newRef := cur.Tree.Root.Children[0].Children[0].Ref
		if oldRef == newRef {
			t.Fatalf("history recovery reused interactive ref via placeholder resource: %s", newRef)
		}
	})
}

func TestPlaceholderResourceTapRowDoesNotInferFromObfuscatedID(t *testing.T) {
	f := rowCapture("it")
	for i := range f.Nodes {
		if f.Nodes[i].ResourceID == "test.fixture:id/title" {
			f.Nodes[i].ResourceID = "test.fixture:id/0_resource_name_obfuscated"
		}
	}
	checkTap(t, f, 2, device.TapNone)
}

var _ = protocol.RoleButton
