package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"
)

const claudeModel = "claude-opus-5-6"

const signInHelp = "Claude needs a sign-in on this computer. Run 'ant auth login' or set ANTHROPIC_API_KEY, " +
	"then start Polymath again. The README has the details."

// order is a request for new questions.
type order struct {
	Topic      string
	Count      int
	Category   string   // the existing category to widen; "" lets Claude name one
	Categories []string // all existing categories
	Have       []string // questions the category already has
}

const writerRules = `You write multiple-choice questions for Polymath, a trivia game played by two well-read adults.

What makes a good question here:
- It is challenging. An educated person should have to think, and should be able to reason towards the answer. Avoid both what everybody knows and pure minutiae such as exact dates. The exception is sport: questions about sport are easy.
- It has exactly one right answer, and none of the wrong ones could be defended as right.
- The three wrong answers are plausible, of the same kind as the right one, and about as long. The right answer must not stand out by its length or detail.
- It stays true for years. Avoid current office holders, records likely to fall, and "the latest".
- It is self-contained, and does not give away its answer or that of another question.
- The note is one or two sentences that add something interesting, such as why a wrong answer is wrong or what happened next. It does not just repeat the answer.
- Across the set, vary the periods, places and kinds of question.

Accuracy matters more than anything else. Check facts with web search wherever you are not certain, and replace a question you cannot confirm. Write plain text without Markdown, in English.`

// writerSchema has one field per wrong answer because a schema cannot ask for
// an array of exactly three.
var writerSchema = json.RawMessage(`{
  "type": "object",
  "additionalProperties": false,
  "required": ["category", "questions"],
  "properties": {
    "category": {"type": "string", "description": "Name of the category, at most 20 characters"},
    "questions": {
      "type": "array",
      "items": {
        "type": "object",
        "additionalProperties": false,
        "required": ["question", "answer", "wrong1", "wrong2", "wrong3", "note"],
        "properties": {
          "question": {"type": "string"},
          "answer": {"type": "string", "description": "The right answer"},
          "wrong1": {"type": "string"},
          "wrong2": {"type": "string"},
          "wrong3": {"type": "string"},
          "note": {"type": "string"}
        }
      }
    }
  }
}`)

func (o order) prompt() string {
	var b strings.Builder
	fmt.Fprintf(&b, "Write %d questions on this topic: %s\n\n", o.Count, o.Topic)
	if o.Category != "" {
		fmt.Fprintf(&b, "They go into the existing category %q; use exactly that name.\n", o.Category)
	} else {
		fmt.Fprintf(&b, "The game already has these categories: %s. If the topic is the same subject as one of them, use that exact name. Otherwise give the new category a short name.\n",
			strings.Join(o.Categories, "; "))
	}
	if len(o.Have) > 0 {
		b.WriteString("\nThe category already has the questions below. Do not repeat them or ask for the same facts.\n")
		for _, q := range o.Have {
			b.WriteString("- " + q + "\n")
		}
	}
	return b.String()
}

// askClaude has Claude write questions. It takes minutes, so run it apart from
// the game. The credentials come from the environment or from `ant auth login`.
func askClaude(ctx context.Context, o order, opts ...option.RequestOption) (string, []question, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Minute)
	defer cancel()
	client := anthropic.NewClient(append([]option.RequestOption{option.WithHTTPClient(directClient())}, opts...)...)
	params := anthropic.BetaMessageNewParams{
		Model:     claudeModel,
		MaxTokens: 64000,
		System:    []anthropic.BetaTextBlockParam{{Text: writerRules}},
		Messages:  []anthropic.BetaMessageParam{anthropic.NewBetaUserMessage(anthropic.NewBetaTextBlock(o.prompt()))},
		Tools: []anthropic.BetaToolUnionParam{{OfWebSearchTool20260318: &anthropic.BetaWebSearchTool20260318Param{
			MaxUses: anthropic.Int(15),
		}}},
		OutputConfig: anthropic.BetaOutputConfigParam{
			Effort: anthropic.BetaOutputConfigEffortMedium,
			Format: anthropic.BetaJSONOutputFormatParam{Schema: writerSchema},
		},
		// If a safety filter declines a harmless topic, another model takes over.
		Fallbacks: anthropic.BetaFallbacksParamOfDefault(),
		Betas:     []anthropic.AnthropicBeta{anthropic.AnthropicBetaServerSideFallback2026_07_01},
	}
	// A long run of searches comes back paused; sending it back continues it.
	for range 6 {
		msg, err := stream(ctx, client, params)
		if lostConnection(err) && ctx.Err() == nil {
			// The part that arrived is of no use, so ask again, but only once:
			// both attempts are billed.
			select {
			case <-time.After(retryPause):
			case <-ctx.Done():
			}
			msg, err = stream(ctx, client, params)
		}
		if err != nil {
			return "", nil, explain(err)
		}
		switch msg.StopReason {
		case anthropic.BetaStopReasonEndTurn:
			return readAnswer(msg, o)
		case anthropic.BetaStopReasonPauseTurn:
			params.Messages = append(params.Messages, msg.ToParam())
			if id := msg.Container.ID; id != "" {
				params.Container = anthropic.BetaMessageNewParamsContainerUnion{OfString: anthropic.String(id)}
			}
		case anthropic.BetaStopReasonRefusal:
			return "", nil, errors.New("Claude declined this topic. Try different wording.")
		default:
			return "", nil, fmt.Errorf("Claude stopped early (%s). Try again, or ask for fewer questions.", msg.StopReason)
		}
	}
	return "", nil, errors.New("Claude did not finish. Try again, or ask for fewer questions.")
}

// retryPause gives a network or tunnel time to come back.
var retryPause = 30 * time.Second

func lostConnection(err error) bool {
	var n net.Error
	return errors.As(err, &n) || errors.Is(err, io.ErrUnexpectedEOF)
}

func stream(ctx context.Context, client anthropic.Client, params anthropic.BetaMessageNewParams) (*anthropic.BetaMessage, error) {
	s := client.Beta.Messages.NewStreaming(ctx, params)
	defer s.Close()
	msg := &anthropic.BetaMessage{}
	for s.Next() {
		if err := msg.Accumulate(s.Current()); err != nil {
			return nil, err
		}
	}
	return msg, s.Err()
}

// readAnswer takes the JSON from the last text block; earlier ones can hold
// remarks between searches. Questions that break the rules are left out.
func readAnswer(msg *anthropic.BetaMessage, o order) (string, []question, error) {
	text := ""
	for _, b := range msg.Content {
		if t, ok := b.AsAny().(anthropic.BetaTextBlock); ok {
			text = t.Text
		}
	}
	var a struct {
		Category  string
		Questions []struct{ Question, Answer, Wrong1, Wrong2, Wrong3, Note string }
	}
	if err := json.Unmarshal([]byte(text), &a); err != nil {
		return "", nil, errors.New("Claude's answer could not be read. Try again.")
	}
	line := func(s string) string { return strings.Join(strings.Fields(s), " ") } // packs are line-based
	var qs []question
	for _, x := range a.Questions {
		q := question{Text: line(x.Question), Note: line(x.Note),
			Options: [4]string{line(x.Answer), line(x.Wrong1), line(x.Wrong2), line(x.Wrong3)}}
		if q.check() == nil {
			qs = append(qs, q)
		}
	}
	name := o.Category
	if name == "" {
		name = shorten(a.Category, 24)
	}
	if name == "" || len(qs) == 0 {
		return "", nil, errors.New("Claude returned no usable questions. Try again with a clearer topic.")
	}
	return name, qs, nil
}

func explain(err error) error {
	var api *anthropic.Error
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return errors.New("Claude took too long. Try again with fewer questions.")
	case errors.As(err, &api):
		switch api.StatusCode {
		case http.StatusUnauthorized:
			return errors.New(signInHelp)
		case http.StatusTooManyRequests, 529:
			return errors.New("Claude is busy or your usage limit is reached. Try again later.")
		}
		return fmt.Errorf("Claude reported an error (%d, request %s): %s", api.StatusCode, api.RequestID, api.Message)
	}
	return fmt.Errorf("could not reach Claude: %w", err)
}
