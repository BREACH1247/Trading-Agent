package signal

import "time"

type Direction string
type Source string

const (
	BUY     Direction = "BUY"
	SELL    Direction = "SELL"
	HOLD    Direction = "HOLD"
)

const (
	SourceNews      Source = "news"
	SourceTechnical Source = "technical"
	SourceEarnings  Source = "earnings"
	SourceMacro     Source = "macro"
	SourceSocial    Source = "social"
)

type Signal struct {
	ID string

	Source    Source
	Ticker    string

	Direction     Direction
	RawConfidence float64

	CalibratedProb float64
	Edge           float64
	KellySize      float64
	MetaProb       float64

	Reasoning string
	RawText   string
	CreatedAt time.Time

	Resolved   bool
	ResolvedAs *Direction
	PnL        *float64
}
