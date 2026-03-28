package macro

import (
	"testing"
)

func TestAffectedTickers_SemiExportControls(t *testing.T) {
	tickers := affectedTickers("US imposes new semiconductor export controls to China")
	found := false
	for _, t2 := range tickers {
		if t2 == "NVDA" {
			found = true
		}
	}
	if !found {
		t.Error("expected NVDA in affected tickers for semiconductor export news")
	}
}

func TestAffectedTickers_FedNews(t *testing.T) {
	tickers := affectedTickers("Federal Reserve raises interest rates by 25 basis points")
	if len(tickers) == 0 {
		t.Error("expected tickers for Fed news")
	}
}
