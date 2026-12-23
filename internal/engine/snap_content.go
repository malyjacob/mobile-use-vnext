package engine

import (
	"context"
	"regexp"
	"strings"
	"unicode"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

// These expressions match entire source fields. No normalization, splitting,
// digit masking or stitching adjacent labels is permitted.
var (
	snapMoney    = regexp.MustCompile("^([¥￥])[0-9]+([.][0-9]{1,2})?$")
	snapRelative = regexp.MustCompile("^[0-9]+(秒前|分钟前|小时前)$")
	snapProgress = regexp.MustCompile("^(下载中 ?|上传中 ?|进度 ?)0*([0-9]{1,2}|100)%$")
	snapSpec     = regexp.MustCompile("(?i)^[0-9. /×x+-]+(B|KB|MB|GB|TB|G|kg|g|ml|L|cm|mm|英寸|寸|件|个|元|折|%)?$")
)

func snapDynamicKind(s string) string {
	for _, re := range []*regexp.Regexp{snapMoney, snapRelative, snapProgress} {
		if m := re.FindStringSubmatch(s); m != nil {
			return m[1]
		}
	}
	return ""
}
func snapFieldCompatible(setA bool, a string, setB bool, b string) bool {
	if setA != setB {
		return false
	}
	if !setA || a == b {
		return true
	}
	kind := snapDynamicKind(a)
	return kind != "" && kind == snapDynamicKind(b)
}

func snapBusinessLabel(s string) bool {
	text := strings.TrimSpace(s)
	if text == "" || snapDynamicKind(text) != "" || snapSpec.MatchString(text) {
		return false
	}
	switch strings.ToLower(text) {
	case "ok", "cancel", "buy", "price", "more", "download", "upload", "progress", "确定", "取消", "确认", "返回", "更多", "详情", "查看", "查看详情", "关注", "购买", "立即购买", "加入购物车", "下单", "价格", "金额", "原价", "现价", "售价", "单价", "优惠价", "订单号", "编号", "型号", "规格", "时间", "下载", "上传", "进度", "下载中", "上传中", "按钮", "图片", "商品", "商品名称", "名称", "标题", "数量", "销量":
		return false
	}
	return strings.IndexFunc(text, unicode.IsLetter) >= 0
}

func snapReadable(n *device.RawNode) bool {
	return n.Visible && !n.Password && (!n.Editable || n.HasPassword)
}

// A field keeps its source kind, position in the readable sequence and the
// nearest named structure. Traversal position alone never identifies a node.
type snapFieldSource struct {
	class, pkg, resource, parent string
	description                  bool
}
type snapField struct {
	source snapFieldSource
	value  optionalString
}
type snapItem struct {
	fields  []snapField
	members map[int]bool
}

func readSnapItem(c *device.Capture, root int, descend bool, budget *matchBudget) (snapItem, bool) {
	item := snapItem{members: make(map[int]bool)}
	var visit func(int, string) bool
	visit = func(i int, parent string) bool {
		if !budget.consumeEvidence() {
			return false
		}
		if i < 0 || i >= len(c.Nodes) || item.members[i] {
			return budget.failMalformed()
		}
		if len(item.members) > maxTier4EvidenceNodes {
			return false
		}
		item.members[i] = true
		n := &c.Nodes[i]
		if descend && n.Truncated {
			return false
		}
		if snapReadable(n) && (i == root || n.TextSet && n.Text != "" || n.DescSet && n.Description != "") {
			if n.EvidenceInvalid {
				return budget.failMalformed()
			}
			if n.HasWindowID && c.Nodes[root].HasWindowID && n.WindowID != c.Nodes[root].WindowID {
				return false
			}
			text, desc, res := optionalStringOf(n)
			key := snapFieldSource{class: n.ClassName, pkg: n.Package, parent: parent}
			if res.set {
				key.resource = res.value
			}
			item.fields = append(item.fields, snapField{key, text})
			key.description = true
			item.fields = append(item.fields, snapField{key, desc})
		}
		if descend {
			if n.ResourceSet && n.ResourceID != "" {
				parent = n.ResourceID
			}
			for _, child := range n.Children {
				if !visit(child, parent) {
					return false
				}
			}
		}
		return true
	}
	ok := visit(root, "")
	return item, ok
}

// Compare corresponding fields, never a sorted bag. A numeric change needs
// one unambiguous source, and cannot be a value taken from another field.
func compareSnapItems(a, b snapItem) (anchors map[string]bool, stable, dynamic, ok bool) {
	if len(a.fields) != len(b.fields) {
		return nil, false, false, false
	}
	anchors = map[string]bool{}
	for i, x := range a.fields {
		y := b.fields[i]
		if x.source != y.source || !snapFieldCompatible(x.value.set, x.value.value, y.value.set, y.value.value) {
			return nil, false, false, false
		}
		if !x.value.set || x.value.value == "" {
			continue
		}
		if x.value.value == y.value.value {
			stable = true
			if snapBusinessLabel(x.value.value) {
				anchors[x.value.value] = true
			}
			continue
		}
		dynamic = true
		kind := snapDynamicKind(x.value.value)
		for j, z := range a.fields {
			if i == j || !z.value.set {
				continue
			}
			if z.source == x.source && snapDynamicKind(z.value.value) == kind || z.value.value == y.value.value || b.fields[j].value.value == x.value.value {
				return nil, false, false, false
			}
		}
	}
	return anchors, stable, dynamic, true
}

// Eliminate candidate anchors that also belong to any other visible item.
// Scan each frame once, charging the matcher's evidence budget.
func uniqueSnapAnchors(c *device.Capture, item snapItem, anchors map[string]bool, budget *matchBudget) bool {
	for i := range c.Nodes {
		if len(anchors) == 0 || !budget.consumeEvidence() {
			return false
		}
		n := &c.Nodes[i]
		if item.members[i] || !snapReadable(n) {
			continue
		}
		if n.TextSet {
			delete(anchors, n.Text)
		}
		if n.DescSet {
			delete(anchors, n.Description)
		}
	}
	return len(anchors) > 0
}

// A field may borrow evidence from its nearest recognizable item only.
// Never climb through a scroll boundary or window root into another row.
func snapItemOwner(c *device.Capture, index int, budget *matchBudget) int {
	for depth := 0; index != c.Root; depth++ {
		if !budget.consumeLineage(depth) {
			return -1
		}
		child := &c.Nodes[index]
		p := child.Parent
		if p < 0 || p >= len(c.Nodes) {
			budget.failMalformed()
			return -1
		}
		if p == c.Root {
			return -1
		}
		parent := &c.Nodes[p]
		if child.HasWindowID && (!parent.HasWindowID || child.WindowID != parent.WindowID) || parent.Scrollable || parent.Parent < 0 {
			return -1
		}
		if parent.Parent >= len(c.Nodes) {
			budget.failMalformed()
			return -1
		}
		above := &c.Nodes[parent.Parent]
		if isSyntheticDisplayRoot(above) {
			return -1
		}
		if parent.EffectiveTap() || above.Scrollable {
			return p
		}
		index = p
	}
	return -1
}

func verifySnapContent(ctx context.Context, old, live *device.Capture, i, j int, folded bool) *protocol.APIError {
	budget := &matchBudget{ctx: ctx, lineageLimit: maxActLineageSteps, lineageDepth: maxActLineageDepth, evidenceLimit: maxTier4EvidenceSteps}
	failure := func() *protocol.APIError {
		if !budget.checkActive() {
			return snapHierarchy()
		}
		return snapChanged()
	}
	for pass := 0; pass < 2; pass++ {
		a, ok := readSnapItem(old, i, folded || pass == 1, budget)
		if !ok {
			return failure()
		}
		b, ok := readSnapItem(live, j, folded || pass == 1, budget)
		if !ok {
			return failure()
		}
		anchors, stable, dynamic, ok := compareSnapItems(a, b)
		if !ok {
			return snapChanged()
		}
		if !dynamic && pass == 0 {
			if stable {
				return nil
			}
			if old.Nodes[i].ResourceSet && old.Nodes[i].ResourceID != "" {
				before, ok := countResourceAnchors(old, budget)
				if !ok {
					return failure()
				}
				after, ok := countResourceAnchors(live, budget)
				if !ok {
					return failure()
				}
				if tier4UniqueResource(&old.Nodes[i], &live.Nodes[j], &resourceCounts{original: before, fresh: after}) {
					return nil
				}
			}
		}
		if uniqueSnapAnchors(old, a, anchors, budget) && uniqueSnapAnchors(live, b, anchors, budget) {
			return nil
		}
		if folded || pass == 1 {
			return failure()
		}
		i, j = snapItemOwner(old, i, budget), snapItemOwner(live, j, budget)
		if i < 0 || j < 0 {
			return failure()
		}
		opts := defaultActMatchOptions().withoutTranslation()
		opts.snap = true
		owner, state := matchActTargetWithOptions(ctx, nil, old, live, &old.Nodes[i], opts)
		if state == actProbeBudgetExhausted || state == actProbeMalformed || state == actProbeCancelled {
			return snapHierarchy()
		}
		if state != actProbeUnique || owner.raw != &live.Nodes[j] {
			return snapChanged()
		}
		if err := snapWindow(old, live, &old.Nodes[i], owner.raw); err != nil {
			return err
		}
	}
	return failure()
}
