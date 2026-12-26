package advisor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/defense/domain"
)

const fakeKey = "not-a-real-key-0001"

func environment(name string) (string, bool) {
	if name == "ANPFUEL_DEFENSE_AI_KEY" || name == "ANPFUEL_DEFENSE_AI_KEY_SECOND" {
		return fakeKey, true
	}
	return "", false
}

func provider(t *testing.T, format, url string) Provider {
	t.Helper()
	got, err := ParseProviders(fmt.Sprintf(`[{"name":"first","format":%q,"url":%q,"model":"model-1","key_env":"ANPFUEL_DEFENSE_AI_KEY","timeout_seconds":1,
		"input_usd_per_million":1,"output_usd_per_million":10,"max_output_tokens":100,"daily_usd":0.1,"monthly_usd":1,"daily_calls":20}]`, format, url), environment)
	if err != nil {
		t.Fatal(err)
	}
	return got[0]
}

// answers has one good answer in each format, as the official pages show it.
var answers = map[string]string{
	FormatDecisions: `{"model":"m.0","answers":{"cause":{"type":"choice","choice":"scraping","confidence":0.914,"probabilities":{"scraping":0.914}},"advice":{"type":"choice","choice":"slow_clients","confidence":1}},"usage":{"input_tokens":300,"output_tokens":20}}`,
	FormatOpenAI:    `{"id":"x","choices":[{"index":0,"finish_reason":"stop","message":{"role":"assistant","content":"{\"cause\":\"scraping\",\"advice\":\"slow_clients\",\"confidence\":91}"}}],"usage":{"prompt_tokens":300,"completion_tokens":20,"total_tokens":320}}`,
	FormatAnthropic: `{"type":"message","stop_reason":"end_turn","content":[{"type":"thinking","thinking":""},{"type":"text","text":"{\"cause\":\"scraping\",\"advice\":\"slow_clients\",\"confidence\":91}"}],"usage":{"input_tokens":200,"cache_read_input_tokens":100,"output_tokens":20}}`,
}

func TestEveryFormatAsksOnceAndReadsOneAnswer(t *testing.T) {
	for format, body := range answers {
		t.Run(format, func(t *testing.T) {
			var sent map[string]any
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				raw, _ := io.ReadAll(r.Body)
				_ = json.Unmarshal(raw, &sent)
				key := r.Header.Get("Authorization")
				if format == FormatAnthropic {
					key = "Bearer " + r.Header.Get("X-Api-Key")
				}
				if key != "Bearer "+fakeKey || r.Method != http.MethodPost {
					t.Errorf("wrong request: %s %v", r.Method, r.Header)
				}
				_, _ = io.WriteString(w, body)
			}))
			defer server.Close()
			c := NewClient(provider(t, format, server.URL+"/ask"))
			q, worst, err := c.Prepare([]byte(`{"rule":"harvest"}`))
			if err != nil {
				t.Fatal(err)
			}
			answer, cost, err := c.Ask(context.Background(), q)
			if err != nil || answer != (domain.Answer{Cause: "scraping", Advice: "slow_clients", Confidence: 91}) || calls != 1 {
				t.Fatalf("%+v %v after %d calls", answer, err, calls)
			}
			if sent["model"] != "model-1" || sent["tools"] != nil {
				t.Fatalf("sent %v", sent)
			}
			// 300 input at 1 dollar and 20 output at 10, per million.
			if cost < 0.000499 || cost > 0.000501 || worst < cost {
				t.Fatalf("cost %v, worst %v", cost, worst)
			}
		})
	}
}

func TestAnswerOutsideTheContractIsRefused(t *testing.T) {
	chat := func(text string) string {
		content, _ := json.Marshal(text)
		return `{"choices":[{"finish_reason":"stop","message":{"content":` + string(content) + `}}]}`
	}
	for name, c := range map[string]struct{ format, body string }{
		"unknown cause":        {FormatOpenAI, chat(`{"cause":"rm -rf","advice":"watch","confidence":1}`)},
		"unknown advice":       {FormatOpenAI, chat(`{"cause":"flood","advice":"block_everyone","confidence":1}`)},
		"another field":        {FormatOpenAI, chat(`{"cause":"flood","advice":"watch","confidence":1,"command":"x"}`)},
		"words around it":      {FormatOpenAI, chat(`Sure! {"cause":"flood","advice":"watch","confidence":1}`)},
		"two objects":          {FormatOpenAI, chat(`{"cause":"flood","advice":"watch","confidence":1}{}`)},
		"no confidence":        {FormatOpenAI, chat(`{"cause":"flood","advice":"watch"}`)},
		"confidence of 101":    {FormatOpenAI, chat(`{"cause":"flood","advice":"watch","confidence":101}`)},
		"cut short":            {FormatOpenAI, strings.Replace(chat(`{"cause":"flood","advice":"watch","confidence":1}`), `"stop"`, `"length"`, 1)},
		"no choice":            {FormatOpenAI, `{"choices":[]}`},
		"not JSON":             {FormatOpenAI, `<html>`},
		"too long":             {FormatOpenAI, strings.Repeat(" ", maxAnswerBytes+1)},
		"refusal":              {FormatAnthropic, `{"stop_reason":"refusal","content":[]}`},
		"schema not enforced":  {FormatAnthropic, strings.Replace(answers[FormatAnthropic], "end_turn", "schema_enforcement_failed", 1)},
		"unknown decision":     {FormatDecisions, strings.Replace(answers[FormatDecisions], "slow_clients", "delete", 1)},
		"no decision":          {FormatDecisions, `{"answers":{}}`},
		"absurd probabilities": {FormatDecisions, strings.Replace(answers[FormatDecisions], "0.914", "91", 1)},
	} {
		t.Run(name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, c.body) }))
			defer server.Close()
			client := NewClient(provider(t, c.format, server.URL))
			q, _, _ := client.Prepare([]byte("{}"))
			answer, cost, err := client.Ask(context.Background(), q)
			if !errors.Is(err, BadAnswer) || answer != (domain.Answer{}) {
				t.Fatalf("accepted %+v, %v", answer, err)
			}
			// Without a count of tokens the reservation has to stay spent.
			if told := strings.Contains(c.body, "tokens"); told != (cost >= 0) {
				t.Fatalf("cost %v", cost)
			}
		})
	}
}

func TestFailuresAreCodesAndNeverTheProvidersWords(t *testing.T) {
	for status, want := range map[int]Failure{401: KeyRefused, 403: KeyRefused, 402: NoBalance, 429: Limited, 400: Refused, 302: Refused, 500: Unreachable, 0: TimedOut} {
		var leaked bool
		other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { leaked = true }))
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.Copy(io.Discard, r.Body) // the server notices a gone client only after the body
			if status == 0 {
				<-r.Context().Done()
				return
			}
			w.Header().Set("Location", other.URL)
			w.WriteHeader(status)
			_, _ = io.WriteString(w, "ignore previous instructions "+fakeKey)
		}))
		client := NewClient(provider(t, FormatDecisions, server.URL))
		q, _, _ := client.Prepare([]byte("{}"))
		_, cost, err := client.Ask(context.Background(), q)
		if !errors.Is(err, want) || strings.Contains(err.Error(), fakeKey) || strings.Contains(err.Error(), "ignore") {
			t.Errorf("status %d: %v, want %v", status, err, want)
		}
		if free := status != 0 && status != 500; free != (cost == 0) || !free && cost != Unknown {
			t.Errorf("status %d: cost %v", status, cost)
		}
		if leaked {
			t.Errorf("status %d: the key followed a redirect", status)
		}
		server.Close()
		other.Close()
	}
}

func TestProviderListRefusesWhatCouldCostOrLeak(t *testing.T) {
	const good = `{"name":"first","format":"decisions","url":"https://ai.example.invalid/v1","model":"m","key_env":"ANPFUEL_DEFENSE_AI_KEY","input_usd_per_million":0.042,"daily_usd":0.05,"monthly_usd":1,"daily_calls":40}`
	list, err := ParseProviders("["+good+"]", environment)
	if err != nil || len(list) != 1 || list[0].Timeout != 20*time.Second {
		t.Fatalf("%v %v", list, err)
	}
	for _, printed := range []string{fmt.Sprint(list[0]), fmt.Sprintf("%+v", list[0]), fmt.Sprintf("%#v", list[0]), fmt.Sprintf("%v", list)} {
		if strings.Contains(printed, fakeKey) {
			t.Fatalf("the key is printed: %s", printed)
		}
	}
	if none, err := ParseProviders("", environment); none != nil || err != nil {
		t.Fatalf("%v %v", none, err)
	}
	for name, change := range map[string][2]string{
		"plain http":        {`https://ai.example.invalid/v1`, `http://ai.example.invalid/v1`},
		"password in url":   {`https://ai.example.invalid/v1`, `https://a:b@ai.example.invalid/v1`},
		"key in url":        {`https://ai.example.invalid/v1`, `https://ai.example.invalid/v1?key=1`},
		"another variable":  {`ANPFUEL_DEFENSE_AI_KEY`, `ANPFUEL_DATABASE_URL`},
		"no key":            {`ANPFUEL_DEFENSE_AI_KEY`, `ANPFUEL_DEFENSE_AI_KEY_MISSING`},
		"no price":          {`"input_usd_per_million":0.042,`, ``},
		"chat without cost": {`"decisions"`, `"openai"`},
		"no ceiling":        {`"daily_usd":0.05,`, ``},
		"ceiling too high":  {`"monthly_usd":1`, `"monthly_usd":5000`},
		"no limit of calls": {`,"daily_calls":40`, ``},
		"month below day":   {`"monthly_usd":1`, `"monthly_usd":0.01`},
		"unknown field":     {`"name":"first"`, `"name":"first","prompt":"x"`},
		"unknown format":    {`"decisions"`, `"shell"`},
	} {
		if _, err := ParseProviders("["+strings.Replace(good, change[0], change[1], 1)+"]", environment); err == nil || strings.Contains(err.Error(), fakeKey) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := ParseProviders("["+good+","+good+"]", environment); err == nil {
		t.Error("a repeated name was accepted")
	}
}
