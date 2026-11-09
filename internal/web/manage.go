package web

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/ldgnu/rssurrection/internal/freshrss"
)

// upstreamStatus maps a FreshRSS error to the status the browser should see.
func upstreamStatus(err error) int {
	switch freshrss.Kind(err) {
	case "bad_request", "not_found":
		return http.StatusBadRequest
	case "timeout":
		return http.StatusGatewayTimeout
	default:
		return http.StatusBadGateway
	}
}

// handleMarkAllRead marks a whole stream as read (everything, one category or
// one feed). FreshRSS does this server-side, so it is one call.
func (s *Server) handleMarkAllRead(w http.ResponseWriter, r *http.Request) {
	if !s.cfg.FreshRSS.Configured() {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "freshrss not configured"})
		return
	}
	if !sameOrigin(r) {
		writeJSON(w, http.StatusForbidden, map[string]any{"error": "cross-origin request refused"})
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxStarBody)
	var req struct {
		Scope string `json:"scope"`
		ID    string `json:"id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid body"})
		return
	}

	var (
		stream freshrss.Stream
		err    error
	)
	switch strings.TrimSpace(req.Scope) {
	case "all":
		stream = freshrss.ReadingList()
	case "saved":
		stream = freshrss.Starred()
	case "category":
		stream, err = freshrss.LabelStream(req.ID)
	case "feed":
		stream, err = freshrss.FeedStream(req.ID)
	default:
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "unknown scope"})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid stream"})
		return
	}
	if err := s.src.MarkAllRead(r.Context(), stream); err != nil {
		s.log.Warn("mark all read failed", "kind", freshrss.Kind(err), "error", err)
		writeJSON(w, upstreamStatus(err), map[string]any{"error": "freshRSS rejected the change"})
		return
	}
	s.invalidateTags()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// handleLabel adds or removes a label on one article.
func (s *Server) handleLabel(w http.ResponseWriter, r *http.Request) {
	if !s.cfg.FreshRSS.Configured() {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "freshrss not configured"})
		return
	}
	if !sameOrigin(r) {
		writeJSON(w, http.StatusForbidden, map[string]any{"error": "cross-origin request refused"})
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxStarBody)
	var req struct {
		Key   string `json:"key"`
		Label string `json:"label"`
		On    bool   `json:"on"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid body"})
		return
	}
	key, err := freshrss.ParseItemKey(req.Key)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid item id"})
		return
	}
	if err := s.src.SetLabel(r.Context(), key, req.Label, req.On); err != nil {
		s.log.Warn("label failed", "kind", freshrss.Kind(err), "error", err)
		writeJSON(w, upstreamStatus(err), map[string]any{"error": "freshRSS rejected the label"})
		return
	}
	s.invalidateTags()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// handleSubscribe adds a feed by URL.
func (s *Server) handleSubscribe(w http.ResponseWriter, r *http.Request) {
	if !s.cfg.FreshRSS.Configured() {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "freshrss not configured"})
		return
	}
	if !sameOrigin(r) {
		writeJSON(w, http.StatusForbidden, map[string]any{"error": "cross-origin request refused"})
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxStarBody)
	var req struct {
		URL string `json:"url"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid body"})
		return
	}
	if err := s.src.QuickAdd(r.Context(), req.URL); err != nil {
		s.log.Warn("subscribe failed", "kind", freshrss.Kind(err), "error", err)
		writeJSON(w, upstreamStatus(err), map[string]any{"error": "freshRSS rejected the feed"})
		return
	}
	s.invalidateTags()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// handleUnsubscribe removes a feed.
func (s *Server) handleUnsubscribe(w http.ResponseWriter, r *http.Request) {
	if !s.cfg.FreshRSS.Configured() {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "freshrss not configured"})
		return
	}
	if !sameOrigin(r) {
		writeJSON(w, http.StatusForbidden, map[string]any{"error": "cross-origin request refused"})
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxStarBody)
	var req struct {
		Feed string `json:"feed"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid body"})
		return
	}
	if err := s.src.Unsubscribe(r.Context(), req.Feed); err != nil {
		s.log.Warn("unsubscribe failed", "kind", freshrss.Kind(err), "error", err)
		writeJSON(w, upstreamStatus(err), map[string]any{"error": "freshRSS rejected the change"})
		return
	}
	s.invalidateTags()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
