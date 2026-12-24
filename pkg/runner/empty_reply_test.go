package runner

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/jrswab/axe/internal/emptyreply"
	"github.com/jrswab/axe/internal/testutil"
)

// openAIEmpty is an OpenAI reply with no content and no tool calls that
// ended with finishReason ("length" when it hit its output-token limit).
func openAIEmpty(finishReason string) testutil.MockLLMResponse {
	return testutil.MockLLMResponse{StatusCode: 200, Body: `{"model":"gpt-4o","choices":[{"message":{"content":null},"finish_reason":"` + finishReason + `"}],"usage":{"prompt_tokens":10,"completion_tokens":8192}}`}
}

type sentRequest struct {
	MaxCompletionTokens *int `json:"max_completion_tokens"`
	Messages            []struct {
		Role    string  `json:"role"`
		Content *string `json:"content"`
	} `json:"messages"`
}

func decodeSent(t *testing.T, body string) sentRequest {
	t.Helper()
	var r sentRequest
	if err := json.Unmarshal([]byte(body), &r); err != nil {
		t.Fatalf("request body: %v", err)
	}
	return r
}

func runEmptyReply(t *testing.T, agentTOML string, responses []testutil.MockLLMResponse, opts Options) (*testutil.MockLLMServer, *Result, error) {
	t.Helper()
	mock := testutil.NewMockLLMServer(t, responses)
	setupTestEnv(t, "[providers.openai]\napi_key = \"fake-key\"\n", "empty-reply", "name = \"empty-reply\"\nmodel = \"openai/gpt-4o\"\n"+agentTOML)
	t.Setenv("AXE_OPENAI_BASE_URL", mock.URL())
	stdout, stderr := newMockStdoutStderr()
	opts.AgentName = "empty-reply"
	opts.Prompt = "Answer the question."
	opts.Workdir = t.TempDir()
	opts.Stdin = strings.NewReader("")
	opts.Stdout, opts.Stderr = stdout, stderr
	res, err := Run(context.Background(), opts)
	return mock, res, err
}

const emptyReplyTools = "tools = [\"list_directory\"]\n"

func TestEmptyReply_off_by_default_keeps_the_empty_success(t *testing.T) {
	mock, res, err := runEmptyReply(t, emptyReplyTools, []testutil.MockLLMResponse{openAIEmpty("length")}, Options{})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Content != "" || res.StopReason != "length" || res.EmptyReplyRetries != 0 {
		t.Fatalf("result = %+v", res)
	}
	if got := mock.RequestCount(); got != 1 {
		t.Fatalf("RequestCount = %d, want 1", got)
	}
}

func TestEmptyReply_should_retry_a_cut_off_reply_with_a_nudge_and_more_room(t *testing.T) {
	mock, res, err := runEmptyReply(t, emptyReplyTools+"[params]\nempty_reply_retries = 1\n",
		[]testutil.MockLLMResponse{openAIEmpty("length"), testutil.OpenAIResponse("the answer")}, Options{})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Content != "the answer" || res.EmptyReplyRetries != 1 {
		t.Fatalf("result = %+v", res)
	}
	if got := mock.RequestCount(); got != 2 {
		t.Fatalf("RequestCount = %d, want 2", got)
	}
	first, second := decodeSent(t, mock.Requests[0].Body), decodeSent(t, mock.Requests[1].Body)
	if first.MaxCompletionTokens != nil {
		t.Errorf("first request max_completion_tokens = %d, want omitted", *first.MaxCompletionTokens)
	}
	if second.MaxCompletionTokens == nil || *second.MaxCompletionTokens != emptyreply.DefaultMaxTokens {
		t.Errorf("retry max_completion_tokens = %v, want %d", second.MaxCompletionTokens, emptyreply.DefaultMaxTokens)
	}
	if len(second.Messages) != len(first.Messages)+1 {
		t.Fatalf("retry has %d messages, want %d (the empty reply dropped, the nudge added)", len(second.Messages), len(first.Messages)+1)
	}
	last := second.Messages[len(second.Messages)-1]
	if last.Role != "user" || last.Content == nil || *last.Content != emptyreply.Nudge {
		t.Errorf("retry's last message = %+v, want the nudge", last)
	}
}

func TestEmptyReply_options_should_override_TOML_and_set_the_cap(t *testing.T) {
	mock, res, err := runEmptyReply(t, emptyReplyTools+"[params]\nmax_tokens = 8192\n",
		[]testutil.MockLLMResponse{openAIEmpty("length"), testutil.OpenAIResponse("ok")},
		Options{EmptyReplyRetries: 1, EmptyReplyMaxTokens: 14000})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.EmptyReplyRetries != 1 {
		t.Fatalf("EmptyReplyRetries = %d, want 1", res.EmptyReplyRetries)
	}
	if got := decodeSent(t, mock.Requests[1].Body).MaxCompletionTokens; got == nil || *got != 14000 {
		t.Fatalf("retry max_completion_tokens = %v, want 14000", got)
	}
}

func TestEmptyReply_should_double_the_agents_cap_when_none_is_configured(t *testing.T) {
	mock, _, err := runEmptyReply(t, emptyReplyTools+"[params]\nmax_tokens = 8192\nempty_reply_retries = 1\n",
		[]testutil.MockLLMResponse{openAIEmpty("length"), testutil.OpenAIResponse("ok")}, Options{})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if got := decodeSent(t, mock.Requests[1].Body).MaxCompletionTokens; got == nil || *got != 16384 {
		t.Fatalf("retry max_completion_tokens = %v, want 16384", got)
	}
}

func TestEmptyReply_should_nudge_a_silent_reply_without_raising_the_cap(t *testing.T) {
	mock, res, err := runEmptyReply(t, emptyReplyTools+"[params]\nmax_tokens = 4096\nempty_reply_retries = 1\n",
		[]testutil.MockLLMResponse{openAIEmpty("stop"), testutil.OpenAIResponse("ok")}, Options{})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Content != "ok" || res.EmptyReplyRetries != 1 {
		t.Fatalf("result = %+v", res)
	}
	if got := decodeSent(t, mock.Requests[1].Body).MaxCompletionTokens; got == nil || *got != 4096 {
		t.Fatalf("retry max_completion_tokens = %v, want 4096 (unchanged)", got)
	}
}

func TestEmptyReply_should_fail_when_retries_are_spent(t *testing.T) {
	mock, res, err := runEmptyReply(t, emptyReplyTools+"[params]\nempty_reply_retries = 1\n",
		[]testutil.MockLLMResponse{openAIEmpty("length"), openAIEmpty("length")}, Options{})
	if !IsRuntimeError(err) {
		t.Fatalf("err = %T %v, want RuntimeError", err, err)
	}
	if !strings.Contains(err.Error(), "cut off at its token limit") || !strings.Contains(err.Error(), "after 1 empty-reply retries") {
		t.Errorf("err = %v", err)
	}
	if res != nil {
		t.Errorf("result = %+v, want nil", res)
	}
	if got := mock.RequestCount(); got != 2 {
		t.Fatalf("RequestCount = %d, want 2", got)
	}
}

func TestEmptyReply_a_retry_should_count_as_a_turn(t *testing.T) {
	mock, _, err := runEmptyReply(t, emptyReplyTools+"max_turns = 1\n[params]\nempty_reply_retries = 3\n",
		[]testutil.MockLLMResponse{openAIEmpty("length")}, Options{})
	if !IsRuntimeError(err) || !strings.Contains(err.Error(), "cut off at its token limit") {
		t.Fatalf("err = %v, want the empty-reply RuntimeError", err)
	}
	if got := mock.RequestCount(); got != 1 {
		t.Fatalf("RequestCount = %d, want 1 (max_turns bounds retries)", got)
	}
}

func TestEmptyReply_should_retry_a_single_shot_reply(t *testing.T) {
	mock, res, err := runEmptyReply(t, "[params]\nempty_reply_retries = 1\n",
		[]testutil.MockLLMResponse{openAIEmpty("length"), testutil.OpenAIResponse("ok")}, Options{})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Content != "ok" || res.EmptyReplyRetries != 1 {
		t.Fatalf("result = %+v", res)
	}
	if got := decodeSent(t, mock.Requests[1].Body).MaxCompletionTokens; got == nil || *got != emptyreply.DefaultMaxTokens {
		t.Fatalf("retry max_completion_tokens = %v, want %d", got, emptyreply.DefaultMaxTokens)
	}
}

func TestEmptyReply_negative_options_should_be_config_errors(t *testing.T) {
	for _, opts := range []Options{{EmptyReplyRetries: -1}, {EmptyReplyMaxTokens: -1}} {
		_, _, err := runEmptyReply(t, "", nil, opts)
		if !IsConfigError(err) {
			t.Errorf("opts %+v: err = %T %v, want ConfigError", opts, err, err)
		}
	}
}

func TestEmptyReply_JSON_should_carry_the_count_only_when_set(t *testing.T) {
	for _, tc := range []struct {
		n    int
		want bool
	}{{0, false}, {2, true}} {
		data, err := json.Marshal(Result{EmptyReplyRetries: tc.n})
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(string(data), `"empty_reply_retries":2`); got != tc.want {
			t.Errorf("n=%d: JSON %s, want empty_reply_retries present=%v", tc.n, data, tc.want)
		}
	}
}
