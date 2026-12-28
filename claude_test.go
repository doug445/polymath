package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2/option"
)

// fakeClaude streams one canned reply per request and keeps the request bodies.
func fakeClaude(t *testing.T, replies ...[2]string) (opts []option.RequestOption, bodies *[]string) {
	bodies = &[]string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		*bodies = append(*bodies, string(b))
		re := replies[min(len(*bodies), len(replies))-1]
		if re[0] == "401" {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(401)
			fmt.Fprint(w, `{"type":"error","error":{"type":"authentication_error","message":"no"}}`)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		if re[0] == "cut" {
			fmt.Fprint(w, "event: message_start\n")
			w.(http.Flusher).Flush()
			panic(http.ErrAbortHandler)
		}
		text, _ := json.Marshal(re[1])
		for _, e := range []string{
			`{"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","model":"claude-opus-5-6","content":[],"stop_reason":null,"usage":{"input_tokens":1,"output_tokens":1}}}`,
			`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
			`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"Let me check that."}}`,
			`{"type":"content_block_stop","index":0}`,
			`{"type":"content_block_start","index":1,"content_block":{"type":"text","text":""}}`,
			`{"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":` + string(text) + `}}`,
			`{"type":"content_block_stop","index":1}`,
			`{"type":"message_delta","delta":{"stop_reason":"` + re[0] + `"},"usage":{"output_tokens":9}}`,
			`{"type":"message_stop"}`,
		} {
			var x struct{ Type string }
			_ = json.Unmarshal([]byte(e), &x)
			fmt.Fprintf(w, "event: %s\ndata: %s\n\n", x.Type, e)
		}
	}))
	t.Cleanup(srv.Close)
	return []option.RequestOption{option.WithBaseURL(srv.URL), option.WithAPIKey("test"), option.WithMaxRetries(0)}, bodies
}

const answer = `{"category":"Roman  Law","questions":[
 {"question":"Who?\nReally","answer":"A","wrong1":"B","wrong2":"C","wrong3":"D","note":"N"},
 {"question":"Twice","answer":"A","wrong1":"a","wrong2":"C","wrong3":"D","note":"N"}]}`

func TestAskClaude(t *testing.T) {
	opts, bodies := fakeClaude(t, [2]string{"pause_turn", "searching"}, [2]string{"end_turn", answer})
	name, qs, err := askClaude(context.Background(), order{Topic: "Roman law", Count: 10, Categories: []string{"History"}}, opts...)
	if err != nil {
		t.Fatal(err)
	}
	// The second question has two equal answers and must be left out.
	if name != "Roman Law" || len(qs) != 1 || qs[0].Text != "Who? Really" || qs[0].Options[0] != "A" {
		t.Fatalf("%q %+v", name, qs)
	}
	if _, back, err := parsePack(formatPack(name, qs)); err != nil || back[0] != qs[0] {
		t.Fatal("does not survive being saved:", err)
	}
	var req struct {
		Model        string
		Fallbacks    any
		Tools        []struct{ Type string }
		Messages     []struct{ Role string }
		OutputConfig struct {
			Effort string
			Format struct {
				Type   string
				Schema map[string]any
			}
		} `json:"output_config"`
	}
	if err := json.Unmarshal([]byte((*bodies)[1]), &req); err != nil {
		t.Fatal(err)
	}
	if req.Model != claudeModel || req.Fallbacks != "default" || req.Tools[0].Type != "web_search_20260318" ||
		req.OutputConfig.Format.Type != "json_schema" || req.OutputConfig.Format.Schema["type"] != "object" || req.OutputConfig.Effort != "medium" {
		t.Errorf("request: %s", (*bodies)[1])
	}
	if len(req.Messages) != 2 || req.Messages[1].Role != "assistant" {
		t.Errorf("a paused turn was not continued: %+v", req.Messages)
	}
}

func TestAskClaudeFailures(t *testing.T) {
	for stop, want := range map[string]string{
		"401": "sign-in", "refusal": "declined", "max_tokens": "stopped early",
		"schema_enforcement_failed": "stopped early", "end_turn": "could not be read", "pause_turn": "did not finish",
	} {
		opts, _ := fakeClaude(t, [2]string{stop, `{"category":`})
		if _, _, err := askClaude(context.Background(), order{Topic: "x", Count: 10}, opts...); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got %v, want %q", stop, err, want)
		}
	}
}

func TestLostConnection(t *testing.T) {
	defer func(d time.Duration) { retryPause = d }(retryPause)
	retryPause = 0
	cut, whole := [2]string{"cut"}, [2]string{"end_turn", answer}
	opts, bodies := fakeClaude(t, cut, whole)
	if _, qs, err := askClaude(context.Background(), order{Topic: "x", Count: 10}, opts...); err != nil || len(qs) != 1 || len(*bodies) != 2 {
		t.Errorf("one cut: %v after %d requests", err, len(*bodies))
	}
	opts, bodies = fakeClaude(t, cut, cut, whole)
	if _, _, err := askClaude(context.Background(), order{Topic: "x", Count: 10}, opts...); err == nil || !strings.Contains(err.Error(), "could not reach") || len(*bodies) != 2 {
		t.Errorf("two cuts: %v after %d requests", err, len(*bodies))
	}
}

func TestWideningPrompt(t *testing.T) {
	p := order{Topic: "history", Count: 10, Category: "History", Have: []string{"Old one?"}}.prompt()
	if !strings.Contains(p, `"History"`) || !strings.Contains(p, "- Old one?") {
		t.Fatal(p)
	}
}
