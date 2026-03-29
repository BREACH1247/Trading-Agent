package macro

import "testing"

func TestCache_GetDefault(t *testing.T) {
	c := NewCache()
	if c.Get() != "No macro context available yet." {
		t.Fatalf("unexpected default: %q", c.Get())
	}
}

func TestCache_SetGet(t *testing.T) {
	c := NewCache()
	c.Set("Fed held rates, risk-on sentiment")
	if c.Get() != "Fed held rates, risk-on sentiment" {
		t.Fatalf("unexpected value: %q", c.Get())
	}
}
