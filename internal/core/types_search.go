package core

import "time"

// SearchFilter selects the messages a search looks in. AnyWord matches a
// message holding any word of Query instead of every word; Conversation
// keeps what the user and the assistant said in sessions clients list,
// outside ExceptRunID; WorkingDir keeps sessions in that directory or below
// it; Since and Until bound when a message was written.
type SearchFilter struct {
	Query        string
	AnyWord      bool
	SessionID    string
	Conversation bool
	ExceptRunID  string
	WorkingDir   string
	Since        time.Time
	Until        time.Time
	Limit        int
}

type SearchResult struct {
	MessageID string    `json:"message_id"`
	SessionID string    `json:"session_id"`
	Role      string    `json:"role,omitempty"`
	Snippet   string    `json:"snippet,omitempty"`
	Provider  string    `json:"provider,omitempty"`
	Model     string    `json:"model,omitempty"`
	Rank      float64   `json:"rank,omitempty"`
	CreatedAt time.Time `json:"created_at,omitempty"`
}

type SearchReport struct {
	Query   string         `json:"query"`
	Results []SearchResult `json:"results"`
}

type SessionSearchResult struct {
	Session Session        `json:"session"`
	Matches []SearchResult `json:"matches"`
}

type SessionSearchReport struct {
	Query string `json:"query"`
	// AnyWord marks matches of some of the query's words, found when no
	// message held all of them.
	AnyWord  bool                  `json:"any_word,omitempty"`
	Sessions []SessionSearchResult `json:"sessions"`
}
