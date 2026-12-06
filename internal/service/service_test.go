package service

import (
	"strings"
	"testing"

	"subhub/internal/subscription"
)

func TestProviderInfoNodesArePrefixedAndMarked(t *testing.T) {
	nodes := []subscription.Node{
		{Name: "剩余流量：1.00 GB", Type: "hysteria2", UpstreamID: 1, UpstreamName: "KTM"},
		{Name: "套餐到期：长期有效", Type: "hysteria2", UpstreamID: 1, UpstreamName: "KTM"},
		{Name: "HK-01", Type: "hysteria2", UpstreamID: 1, UpstreamName: "KTM"},
		// A profile-level name prefix must not hide an already-marked node.
		{Name: "自用 · 剩余流量：2.00 GB", Type: "hysteria2", UpstreamID: 1, UpstreamName: "KTM", Info: true},
	}
	out := addQuotaInfoNodes(nodes, nil)
	if len(out) != 4 {
		t.Fatalf("unexpected node count: %+v", out)
	}
	if !out[0].Info || !strings.HasPrefix(out[0].Name, "KTM · 剩余流量") {
		t.Fatalf("quota node not prefixed/marked: %+v", out[0])
	}
	if !out[1].Info || !strings.HasPrefix(out[1].Name, "KTM · 套餐到期") {
		t.Fatalf("expiry node not prefixed/marked: %+v", out[1])
	}
	if out[2].Name != "KTM · 自用 · 剩余流量：2.00 GB" || !out[2].Info {
		t.Fatalf("prefixed info node not handled: %+v", out[2])
	}
	if out[3].Info || out[3].Name != "HK-01" {
		t.Fatalf("real node was modified or not moved after info nodes: %+v", out[3])
	}
}
