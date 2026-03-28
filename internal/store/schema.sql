CREATE TABLE IF NOT EXISTS signals (
    id TEXT PRIMARY KEY,
    ticker TEXT NOT NULL,
    source TEXT NOT NULL,
    direction TEXT NOT NULL,
    raw_confidence REAL NOT NULL,
    calibrated_prob REAL,
    edge REAL,
    kelly_size REAL,
    meta_prob REAL,
    reasoning TEXT,
    raw_text TEXT,
    created_at DATETIME NOT NULL,
    resolved INTEGER DEFAULT 0,
    resolved_as TEXT,
    pnl REAL
);

CREATE TABLE IF NOT EXISTS positions (
    id TEXT PRIMARY KEY,
    ticker TEXT NOT NULL,
    signal_id TEXT NOT NULL,
    entry_price REAL NOT NULL,
    size_usd REAL NOT NULL,
    shares REAL NOT NULL,
    opened_at DATETIME NOT NULL,
    closed_at DATETIME,
    exit_price REAL,
    pnl REAL,
    status TEXT DEFAULT 'open'
);

CREATE TABLE IF NOT EXISTS engine_accuracy (
    source TEXT PRIMARY KEY,
    accuracy REAL NOT NULL DEFAULT 0.5,
    updated_at DATETIME NOT NULL
);

CREATE TABLE IF NOT EXISTS meta_weights (
    source TEXT PRIMARY KEY,
    weight REAL NOT NULL DEFAULT 0.2,
    updated_at DATETIME NOT NULL
);
