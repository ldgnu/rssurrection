package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
)

const askPrompt = `Sos el asistente de lectura de RSSurrection. Te paso el texto de una nota ` +
	`y una pregunta del lector. Respondé en español rioplatense, en 2 a 4 oraciones, ` +
	`usando sólo lo que dice la nota. Si la nota no lo responde, decilo en una oración: ` +
	`"La nota no lo dice." No inventes datos, fechas ni cifras.`

// Ask responde una pregunta sobre el texto de una nota.
func (c *Client) Ask(ctx context.Context, title, body, question string) (string, error) {
	question = strings.TrimSpace(question)
	if len([]rune(question)) < 3 {
		return "", errors.New("ai: question too short")
	}
	if len([]rune(question)) > 500 {
		question = string([]rune(question)[:500])
	}
	body = strings.TrimSpace(body)
	if body == "" {
		return "", errors.New("ai: empty article")
	}
	if len(body) > maxInput {
		body = body[:maxInput]
	}

	payload := map[string]any{
		"model": c.model,
		"messages": []map[string]string{
			{"role": "system", "content": askPrompt},
			{"role": "user", "content": "Titular: " + title + "\n\nNota:\n" + body + "\n\nPregunta: " + question},
		},
		"temperature": 0.3,
		"max_tokens":  700,
		"stream":      false,
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+"/chat/completions", bytes.NewReader(raw))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.key)
	req.Header.Set("User-Agent", "RSSurrection/0.1 (+https://github.com/ldgnu/rssurrection)")
	req.Header.Set("X-Title", "RSSurrection")

	resp, err := c.hc.Do(req)
	if err != nil {
		return "", fmt.Errorf("ai: request failed: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	bodyResp, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes))
	if err != nil {
		return "", fmt.Errorf("ai: cannot read response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return "", &StatusError{Code: resp.StatusCode, Body: snippet(bodyResp)}
	}
	var out struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(bodyResp, &out); err != nil {
		return "", fmt.Errorf("ai: bad response: %w", err)
	}
	if len(out.Choices) == 0 {
		return "", errors.New("ai: empty answer")
	}
	answer := strings.TrimSpace(out.Choices[0].Message.Content)
	if answer == "" {
		return "", errors.New("ai: empty answer")
	}
	return answer, nil
}

// StatusError carries the upstream HTTP status so callers can tell "sin saldo"
// from "clave inválida".
type StatusError struct {
	Code int
	Body string
}

func (e *StatusError) Error() string { return fmt.Sprintf("ai: upstream status %d", e.Code) }

// Reason devuelve un mensaje en castellano para mostrarle al usuario.
func (e *StatusError) Reason() string {
	switch e.Code {
	case http.StatusPaymentRequired:
		return "El proveedor de IA no tiene saldo."
	case http.StatusUnauthorized, http.StatusForbidden:
		return "La clave de IA no es válida."
	case http.StatusTooManyRequests:
		return "El proveedor de IA está limitando los pedidos."
	default:
		if e.Code >= 500 {
			return "El proveedor de IA no responde."
		}
		return "El proveedor de IA rechazó el pedido."
	}
}

func snippet(b []byte) string {
	s := strings.TrimSpace(string(b))
	if len(s) > 200 {
		s = s[:200]
	}
	return s
}
