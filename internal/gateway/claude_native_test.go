package gateway

import (
	"testing"
	"time"
)

func TestClaudeNativeEvents(t *testing.T) {
	was := claudeTUIRuns
	claudeTUIRuns = true
	t.Cleanup(func() { claudeTUIRuns = was })
	for _, tc := range []struct {
		name string
		req  Request
		want bool
	}{
		{"plain", Request{}, false}, {"stream", Request{Stream: true}, true}, {"tools", Request{Tools: []Tool{{Name: "lookup"}}}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("MAGPIE_CLAUDE_NATIVE_EVENTS", "1")
			if got := nativeEvents(&tc.req); got != tc.want {
				t.Fatalf("native events = %v", got)
			}
			if tc.want {
				if _, code := claudeTUI(&tc.req, claudeCLI{path: "claude"}); code != "native-events" || wantTUI(&tc.req) {
					t.Fatalf("inconsistent run selection %s", code)
				}
			}
			t.Setenv("MAGPIE_CLAUDE_NATIVE_EVENTS", "")
			if nativeEvents(&tc.req) {
				t.Fatal("changed default")
			}
		})
	}
}

func TestClaudeNativeEventsThreeCalls(t *testing.T) {
	c := newTUICalls(t)
	first := c.run.segment
	c.write(
		se(`{"type":"message_start","message":{"id":"msg_call","model":"claude-haiku-5-5","usage":{"input_tokens":3}}}`),
		se(`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`),
		se(`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"reading"}}`),
		se(`{"type":"content_block_stop","index":0}`),
	)
	early := make(chan Event, 64)
	go func() {
		defer close(early)
		for e := range first {
			early <- e
		}
	}()
	var prefix []Event
	deadline := time.After(3 * time.Second)
	for {
		select {
		case e, ok := <-early:
			if !ok {
				t.Fatal("ended early")
			}
			prefix = append(prefix, e)
			if e.Text == "reading" {
				goto tools
			}
		case <-deadline:
			t.Fatal("text held until message end")
		}
	}
tools:
	c.write(
		se(`{"type":"content_block_start","index":1,"content_block":{"type":"tool_use","id":"toolu_a","name":"mcp__tools__Read","input":{}}}`),
		se(`{"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":"{\"p\":1}"}}`),
		se(`{"type":"content_block_stop","index":1}`),
		se(`{"type":"content_block_start","index":2,"content_block":{"type":"tool_use","id":"toolu_b","name":"mcp__tools__Read","input":{}}}`),
		se(`{"type":"content_block_delta","index":2,"delta":{"type":"input_json_delta","partial_json":"{\"p\":1}"}}`),
		se(`{"type":"content_block_stop","index":2}`),
		se(`{"type":"content_block_start","index":3,"content_block":{"type":"tool_use","id":"toolu_c","name":"mcp__tools__Read","input":{}}}`),
		se(`{"type":"content_block_delta","index":3,"delta":{"type":"input_json_delta","partial_json":"{\"p\":1}"}}`),
		se(`{"type":"content_block_stop","index":3}`),
		se(`{"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"output_tokens":40}}`),
		se(`{"type":"message_stop"}`),
	)
	replay := make(chan Event, 64)
	go func() {
		defer close(replay)
		for _, e := range prefix {
			replay <- e
		}
		for e := range early {
			replay <- e
		}
	}()
	text, calls, stop, _, raw := c.reply(replay)
	if text != "reading" || len(calls) != 3 || stop != "tool_use" {
		t.Fatal(raw)
	}
	for i, id := range []string{"toolu_a", "toolu_b", "toolu_c"} {
		if calls[i] != id+`{"p":1}` {
			t.Fatal(calls)
		}
	}
}
