package store

import (
	"database/sql"
	_ "embed"
	"fmt"
	"time"

	_ "github.com/mattn/go-sqlite3"
	"github.com/BREACH1247/AlpacaAgent/internal/signal"
)

//go:embed schema.sql
var schema string

type DB struct {
	db *sql.DB
}

func Open(path string) (*DB, error) {
	db, err := sql.Open("sqlite3", path)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	if _, err := db.Exec(schema); err != nil {
		return nil, fmt.Errorf("apply schema: %w", err)
	}
	return &DB{db: db}, nil
}

func (s *DB) Close() error {
	return s.db.Close()
}

func (s *DB) InsertSignal(sig signal.Signal) error {
	_, err := s.db.Exec(`
		INSERT INTO signals (id, ticker, source, direction, raw_confidence, calibrated_prob,
		edge, kelly_size, meta_prob, reasoning, raw_text, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		sig.ID, sig.Ticker, string(sig.Source), string(sig.Direction),
		sig.RawConfidence, sig.CalibratedProb, sig.Edge, sig.KellySize,
		sig.MetaProb, sig.Reasoning, sig.RawText, sig.CreatedAt,
	)
	return err
}

func (s *DB) UnresolvedSignals() ([]signal.Signal, error) {
	rows, err := s.db.Query(`SELECT id, ticker, source, direction, raw_confidence, edge, created_at FROM signals WHERE resolved = 0`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var signals []signal.Signal
	for rows.Next() {
		var sig signal.Signal
		var src, dir string
		if err := rows.Scan(&sig.ID, &sig.Ticker, &src, &dir, &sig.RawConfidence, &sig.Edge, &sig.CreatedAt); err != nil {
			return nil, err
		}
		sig.Source = signal.Source(src)
		sig.Direction = signal.Direction(dir)
		signals = append(signals, sig)
	}
	return signals, rows.Err()
}

func (s *DB) ResolveSignal(id string, direction signal.Direction, pnl float64) error {
	_, err := s.db.Exec(`UPDATE signals SET resolved=1, resolved_as=?, pnl=? WHERE id=?`,
		string(direction), pnl, id)
	return err
}

func (s *DB) GetEngineAccuracy(source string) (float64, error) {
	var acc float64
	err := s.db.QueryRow(`SELECT accuracy FROM engine_accuracy WHERE source=?`, source).Scan(&acc)
	if err == sql.ErrNoRows {
		return 0.5, nil // default 50%
	}
	return acc, err
}

func (s *DB) SetEngineAccuracy(source string, accuracy float64) error {
	_, err := s.db.Exec(`
		INSERT INTO engine_accuracy (source, accuracy, updated_at) VALUES (?, ?, ?)
		ON CONFLICT(source) DO UPDATE SET accuracy=excluded.accuracy, updated_at=excluded.updated_at`,
		source, accuracy, time.Now(),
	)
	return err
}

func (s *DB) GetMetaWeights() (map[string]float64, error) {
	rows, err := s.db.Query(`SELECT source, weight FROM meta_weights`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	weights := make(map[string]float64)
	for rows.Next() {
		var src string
		var w float64
		if err := rows.Scan(&src, &w); err != nil {
			return nil, err
		}
		weights[src] = w
	}
	return weights, rows.Err()
}

func (s *DB) SetMetaWeights(weights map[string]float64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	for src, w := range weights {
		_, err := tx.Exec(`
			INSERT INTO meta_weights (source, weight, updated_at) VALUES (?, ?, ?)
			ON CONFLICT(source) DO UPDATE SET weight=excluded.weight, updated_at=excluded.updated_at`,
			src, w, time.Now(),
		)
		if err != nil {
			tx.Rollback()
			return err
		}
	}
	return tx.Commit()
}
