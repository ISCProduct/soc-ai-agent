package repositories

import "testing"

// registryGateWhere は値を ? で渡すので、生成される SQL の文字列だけでは値の取り違えが分からない。
// 条件と値をここで直接確かめる（#2859 のレビュー）。
func TestRegistryGateWhere(t *testing.T) {
	t.Run("ゲート有効", func(t *testing.T) {
		t.Setenv("COMPANY_REGISTRY_GATE", "true")
		query, value, ok := registryGateWhere()
		if !ok || query != "companies.registry_status = ?" || value != "verified" {
			t.Fatalf("registryGateWhere() = (%q, %q, %v), want (%q, %q, true)",
				query, value, ok, "companies.registry_status = ?", "verified")
		}
	})
	t.Run("ゲート無効", func(t *testing.T) {
		t.Setenv("COMPANY_REGISTRY_GATE", "")
		if query, value, ok := registryGateWhere(); ok || query != "" || value != "" {
			t.Fatalf("registryGateWhere() = (%q, %q, %v), want 空・false", query, value, ok)
		}
	})
}
