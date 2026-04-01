package llm

import "testing"

func TestParseClassifyResponse(t *testing.T) {
	dir, conf, reason, err := ParseClassifyResponse("BUY|0.75|Strong demand")
	if err != nil {
		t.Fatal(err)
	}
	if dir != "BUY" || conf != 0.75 || reason != "Strong demand" {
		t.Errorf("got %s %f %q", dir, conf, reason)
	}
}

func TestParseClassifyResponse_MarkdownFence(t *testing.T) {
	raw := "```json\nBUY|0.5|ok\n```"
	dir, conf, _, err := ParseClassifyResponse(raw)
	if err != nil {
		t.Fatal(err)
	}
	if dir != "BUY" || conf != 0.5 {
		t.Errorf("got %s %f", dir, conf)
	}
}

func TestParseClassifyResponse_Invalid(t *testing.T) {
	_, _, _, err := ParseClassifyResponse("not a valid line")
	if err == nil {
		t.Fatal("expected error")
	}
}
