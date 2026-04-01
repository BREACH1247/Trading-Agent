package store

import (
	"os"
	"testing"
	"time"

	"github.com/BREACH1247/AlpacaAgent/internal/signal"
)

func TestDB_InsertAndQuerySignal(t *testing.T) {
	db, err := Open(":memory:")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer db.Close()

	sig := signal.Signal{
		ID:            "sig-1",
		Ticker:        "NVDA",
		Source:        signal.SourceNews,
		Direction:     signal.BUY,
		RawConfidence: 0.72,
		Edge:          0.22,
		CreatedAt:     time.Now(),
	}
	if err := db.InsertSignal(sig); err != nil {
		t.Fatalf("insert: %v", err)
	}

	signals, err := db.UnresolvedSignals()
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	if len(signals) != 1 {
		t.Fatalf("expected 1 signal, got %d", len(signals))
	}
	if signals[0].Ticker != "NVDA" {
		t.Errorf("expected NVDA, got %s", signals[0].Ticker)
	}
}

func TestDB_EngineAccuracy(t *testing.T) {
	db, err := Open(":memory:")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer db.Close()

	if err := db.SetEngineAccuracy(string(signal.SourceNews), 0.63); err != nil {
		t.Fatalf("set accuracy: %v", err)
	}
	acc, err := db.GetEngineAccuracy(string(signal.SourceNews))
	if err != nil {
		t.Fatalf("get accuracy: %v", err)
	}
	if acc != 0.63 {
		t.Errorf("expected 0.63, got %f", acc)
	}
}

func TestDB_MetaWeights(t *testing.T) {
	db, err := Open(":memory:")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer db.Close()

	weights := map[string]float64{
		string(signal.SourceNews):      0.35,
		string(signal.SourceTechnical): 0.40,
	}
	if err := db.SetMetaWeights(weights); err != nil {
		t.Fatalf("set weights: %v", err)
	}
	got, err := db.GetMetaWeights()
	if err != nil {
		t.Fatalf("get weights: %v", err)
	}
	if got[string(signal.SourceNews)] != 0.35 {
		t.Errorf("expected 0.35, got %f", got[string(signal.SourceNews)])
	}
}

func init() {
	os.Setenv("CGO_ENABLED", "1")
}
