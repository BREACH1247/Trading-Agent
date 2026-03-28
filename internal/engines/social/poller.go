package social

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/BREACH1247/ProboAgent/internal/groq"
	"github.com/BREACH1247/ProboAgent/internal/queue"
	"github.com/BREACH1247/ProboAgent/internal/signal"
	"github.com/google/uuid"
)

const (
	redditBaseURL    = "https://www.reddit.com/r/wallstreetbets/search.json"
	mentionThreshold = 10 // min mentions per hour to fire signal
	pollInterval     = 30 * time.Minute
)

type redditPost struct {
	Title    string `json:"title"`
	Selftext string `json:"selftext"`
	Score    int    `json:"score"`
}

type redditResponse struct {
	Data struct {
		Children []struct {
			Data redditPost `json:"data"`
		} `json:"children"`
	} `json:"data"`
}

type Engine struct {
	groq       *groq.Client
	httpClient *http.Client
	watchlist  func() []string
}

func NewEngine(groqClient *groq.Client, watchlist func() []string) *Engine {
	return &Engine{
		groq:       groqClient,
		httpClient: &http.Client{Timeout: 10 * time.Second},
		watchlist:  watchlist,
	}
}

func (e *Engine) Name() string { return string(signal.SourceSocial) }

func (e *Engine) Run(ctx context.Context, q queue.Queue) error {
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()
	e.poll(q)
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
			e.poll(q)
		}
	}
}

func (e *Engine) poll(q queue.Queue) {
	for _, ticker := range e.watchlist() {
		posts, err := fetchRedditPosts(redditBaseURL, ticker)
		if err != nil {
			log.Printf("social: reddit %s: %v", ticker, err)
			continue
		}
		if len(posts) == 0 {
			continue
		}
		// Build combined text from top posts
		var texts []string
		for i, p := range posts {
			if i >= 5 {
				break
			}
			texts = append(texts, p.Title+" "+p.Selftext)
		}
		combined := strings.Join(texts, " ")

		sig, ok := mentionVelocitySignal(ticker, len(posts), mentionThreshold, combined)
		if !ok {
			continue
		}

		// Use Groq to refine direction from post content
		dir, conf, reason, err := e.groq.Classify(combined, ticker)
		if err != nil || dir == "HOLD" {
			continue
		}
		sig.Direction = signal.Direction(dir)
		sig.RawConfidence = conf
		sig.Reasoning = reason

		if err := q.Publish(sig); err != nil {
			log.Printf("social: publish: %v", err)
		}
	}
}

func fetchRedditPosts(baseURL, ticker string) ([]redditPost, error) {
	url := fmt.Sprintf("%s?q=%s&sort=new&limit=25&restrict_sr=on", baseURL, ticker)
	req, _ := http.NewRequest("GET", url, nil)
	req.Header.Set("User-Agent", "probo-agent/1.0")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var r redditResponse
	if err := json.NewDecoder(resp.Body).Decode(&r); err != nil {
		return nil, err
	}
	var posts []redditPost
	for _, child := range r.Data.Children {
		posts = append(posts, child.Data)
	}
	return posts, nil
}

func mentionVelocitySignal(ticker string, mentionCount, threshold int, text string) (signal.Signal, bool) {
	if mentionCount < threshold {
		return signal.Signal{}, false
	}
	confidence := math.Min(0.5+float64(mentionCount)/100.0, 0.80)
	return signal.Signal{
		ID:            uuid.New().String(),
		Source:        signal.SourceSocial,
		Ticker:        ticker,
		Direction:     signal.BUY, // refined by Groq after
		RawConfidence: confidence,
		Reasoning:     fmt.Sprintf("%d WSB mentions", mentionCount),
		RawText:       text,
		CreatedAt:     time.Now(),
	}, true
}
