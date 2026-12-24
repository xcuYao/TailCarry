package i18n

import "testing"

func TestCatalogParity(t *testing.T) {
	zh := catalog[LangZH]
	en := catalog[LangEN]
	for k := range zh {
		if _, ok := en[k]; !ok {
			t.Errorf("missing English translation for key %q", k)
		}
	}
	for k := range en {
		if _, ok := zh[k]; !ok {
			t.Errorf("missing Chinese translation for key %q", k)
		}
	}
}

func TestSwitchAndLookup(t *testing.T) {
	Set(LangEN)
	if Current() != LangEN || T("nav.clipboard") != "Clipboard" {
		t.Fatalf("en lookup failed: lang=%s val=%q", Current(), T("nav.clipboard"))
	}
	Set(LangZH)
	if Current() != LangZH || T("nav.clipboard") != "剪贴板" {
		t.Fatalf("zh lookup failed: lang=%s val=%q", Current(), T("nav.clipboard"))
	}
	if T("nonexistent.key") != "nonexistent.key" {
		t.Fatalf("fallback key mismatch")
	}
}
