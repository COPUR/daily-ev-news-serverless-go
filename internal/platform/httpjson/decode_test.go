package httpjson

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type contract struct {
	Name       string         `json:"name"`
	Count      int            `json:"count"`
	Attributes map[string]int `json:"attributes"`
}

func decodeBody(t *testing.T, body string, maxBytes int64) (contract, int, error) {
	t.Helper()
	r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
	var into contract
	status, err := Decode(httptest.NewRecorder(), r, &into, maxBytes)
	return into, status, err
}

func TestDecodeReadsOneBoundedStrictDocument(t *testing.T) {
	cases := []struct {
		name       string
		body       string
		maxBytes   int64
		wantStatus int
		wantErr    error
	}{
		{"one document", `{"name":"a","count":2}`, 1024, 0, nil},
		{"one document and trailing whitespace", "{\"name\":\"a\"}\n\t ", 1024, 0, nil},
		{"empty", ``, 1024, http.StatusBadRequest, ErrBodyEmpty},
		{"only whitespace", " \n", 1024, http.StatusBadRequest, ErrBodyEmpty},
		{"over the bound", `{"name":"` + strings.Repeat("x", 64) + `"}`, 16, http.StatusRequestEntityTooLarge, ErrBodyTooLarge},
		{"truncated", `{"name":"a"`, 1024, http.StatusBadRequest, ErrBodyTruncated},
		{"malformed", `{"name" "a"}`, 1024, http.StatusBadRequest, ErrBodyMalformed},
		{"not an object", `"just a string"`, 1024, http.StatusBadRequest, ErrBodyWrongType},
		{"wrong type", `{"count":"two"}`, 1024, http.StatusBadRequest, ErrBodyWrongType},
		{"wrong type under a caller-chosen key", `{"attributes":{"zzzCallerKey":"x"}}`, 1024, http.StatusBadRequest, ErrBodyWrongType},
		{"unknown field", `{"zzzCallerField":1}`, 1024, http.StatusBadRequest, ErrBodyUnknownField},
		{"second document", `{"name":"a"}{"name":"b"}`, 1024, http.StatusBadRequest, ErrBodySecondDocument},
		{"trailing garbage", `{"name":"a"} zzzCallerTail`, 1024, http.StatusBadRequest, ErrBodySecondDocument},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, status, err := decodeBody(t, tc.body, tc.maxBytes)
			if status != tc.wantStatus {
				t.Errorf("status = %d, want %d", status, tc.wantStatus)
			}
			if tc.wantErr == nil {
				if err != nil {
					t.Fatalf("err = %v", err)
				}
				return
			}
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("err = %v, want %v", err, tc.wantErr)
			}
			var refusal *DecodeError
			if !errors.As(err, &refusal) || refusal.Detail == "" {
				t.Errorf("err = %#v; want a DecodeError with a detail", err)
			}
			if errors.Unwrap(err) != nil {
				t.Error("a refusal must not wrap the decoder's error, whose text is the caller's")
			}
			if strings.Contains(err.Error(), "zzzCaller") {
				t.Errorf("the refusal %q carries the caller's text", err)
			}
		})
	}
}

func TestDecodeFillsTheContract(t *testing.T) {
	got, _, err := decodeBody(t, `{"name":"a","count":2,"attributes":{"k":1}}`, 1024)
	if err != nil || got.Name != "a" || got.Count != 2 || got.Attributes["k"] != 1 {
		t.Fatalf("got %+v, %v", got, err)
	}
}

func TestDecodeRefusesARequestWithNoBody(t *testing.T) {
	r := httptest.NewRequest(http.MethodPost, "/", nil)
	r.Body = nil
	status, err := Decode(httptest.NewRecorder(), r, new(contract), 1024)
	if status != http.StatusBadRequest || !errors.Is(err, ErrBodyEmpty) {
		t.Fatalf("status %d, err %v", status, err)
	}
}

// The finding this package closes (SR-2): a field named with the caller's
// text is refused, and neither the answer nor the log line names it. The
// handler below is how every context's adapter composes the helpers.
func TestAnUnknownFieldNamedByTheCallerNeverReachesTheLog(t *testing.T) {
	const callerText = "zzz-caller-chose-this-field-name"
	var logged bytes.Buffer
	log := slog.New(slog.NewJSONHandler(&logged, nil))

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		status, err := Decode(w, r, new(contract), 1024)
		if err != nil {
			log.WarnContext(r.Context(), "request refused", slog.Int("status", status), slog.String("cause", Cause(err, nil)))
			if err := Write(w, status, map[string]string{"code": "invalid_request_body"}); err != nil {
				t.Fatal(err)
			}
			return
		}
		_ = Write(w, http.StatusNoContent, nil)
	})

	for name, body := range map[string]string{
		"top level":           `{"` + callerText + `":1}`,
		"nested":              `{"attributes":{"k":1},"` + callerText + `":{"deeper":true}}`,
		"after a known field": `{"name":"a","` + callerText + `":"v"}`,
	} {
		t.Run(name, func(t *testing.T) {
			logged.Reset()
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body)))
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status %d", rec.Code)
			}
			if logged.Len() == 0 {
				t.Fatal("nothing was logged; the test is not observing the log")
			}
			for where, text := range map[string]string{"log": logged.String(), "body": rec.Body.String()} {
				if strings.Contains(text, callerText) {
					t.Errorf("the %s carries the caller's field name: %s", where, text)
				}
			}
			var line map[string]any
			if err := json.Unmarshal(logged.Bytes(), &line); err != nil {
				t.Fatal(err)
			}
			if want := "request_body_unknown_field: the body names a field this contract does not have"; line["cause"] != want {
				t.Errorf("cause = %q, want %q", line["cause"], want)
			}
		})
	}
}

// Whatever key the caller names, the rendered cause is the same fixed text.
func FuzzCauseOfAnUnknownFieldIsFixed(f *testing.F) {
	for _, seed := range []string{"x", "zzzCallerField", "name\u0000", " ", `"quoted"`, "a.b.c", strings.Repeat("k", 300)} {
		f.Add(seed)
	}
	const want = "request_body_unknown_field: the body names a field this contract does not have"
	f.Fuzz(func(t *testing.T, key string) {
		body, err := json.Marshal(map[string]int{key: 1})
		if err != nil {
			t.Skip()
		}
		r := httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(body))
		_, err = Decode(httptest.NewRecorder(), r, new(struct{}), 1<<20)
		if got := Cause(err, nil); got != want {
			t.Fatalf("Cause = %q for key %q, want %q", got, key, want)
		}
	})
}
