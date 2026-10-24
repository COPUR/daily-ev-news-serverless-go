package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	acqapp "github.com/COPUR/daily-ev-news-serverless-go/internal/acquisition/application"
	cntapp "github.com/COPUR/daily-ev-news-serverless-go/internal/content/application"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	tminbound "github.com/COPUR/daily-ev-news-serverless-go/internal/tenantmanagement/adapters/inbound"
)

// The console journal is what makes the console remember across restarts.
//
// The stores behind every stage are in memory and begin empty with the
// process. When the console is given a data directory (CONSOLE_DATA_DIR,
// which `make run-local` sets), it appends to <dir>/journal.jsonl each
// command a page sent that a route accepted, and each relay press. At the
// next start it replays the file before it serves a page, so the pages show
// what the operator left. A replay re-sends the operator's own history:
//
//   - through the routes, never into a store. A replayed command is admitted,
//     validated and refused exactly as it was the first time (ADR-0033).
//   - under the subject who sent it, with a credential minted for the replay.
//     No credential is ever written down (ADR-0029).
//   - at the instant it was first sent, so every time a later command names,
//     such as an approval's or a publication's, still falls where it fell.
//   - with the identities the use cases minted the first time, so records
//     come back under the ids the pages showed.
//   - without reaching outside the console. What a collection read and what
//     a speech model rendered the first time are kept beside the journal and
//     handed back, so a replay never reads a source again and never calls a
//     model again.
//
// It is a developer harness's memory. It is not an event store, a backup or
// evidence of anything: it lives under build/, git never sees it, and
// deleting the data directory (`make run-local-reset`) starts the console
// empty.

const (
	journalFileName = "journal.jsonl"
	journalReadsDir = "journal-reads"

	// The two kinds of entry: a command a page sent to a route, and a press
	// of the relay, which is a worker and has no route.
	entryRoute = "route"
	entryRelay = "relay"

	// The two kinds of read from outside the console a command can make.
	readFetch  = "fetch"
	readSpeech = "speech"

	// journalSkew is how far past this machine's clock a remembered instant
	// may be before the replay refuses the file as not this machine's.
	journalSkew = time.Minute

	// maxJournalLine bounds one remembered command. Bodies read from outside
	// are kept beside the journal, so a line is a command and its ids.
	maxJournalLine = 4 << 20
)

// journalEntry is one remembered command.
type journalEntry struct {
	Seq     uint64          `json:"seq"`
	At      time.Time       `json:"at"`
	Kind    string          `json:"kind"`
	Subject string          `json:"subject"`
	Tenant  string          `json:"tenant,omitempty"`
	Method  string          `json:"method,omitempty"`
	Path    string          `json:"path,omitempty"`
	Body    json.RawMessage `json:"body,omitempty"`
	// Ids are the identities the use cases minted while the command ran,
	// in the order they were asked for.
	Ids []string `json:"ids,omitempty"`
	// Reads are what the command read from outside the console, in order.
	Reads []journalRead `json:"reads,omitempty"`
}

// journalRead is one read from outside the console: the result, kept as a
// file named by its hash, or the refusal the read met.
type journalRead struct {
	Kind string `json:"kind"`
	Blob string `json:"blob,omitempty"`
	// Failed names the refusal a read met: a connector's fetch reason,
	// "unsupported_voice", or "other". "unkept" is a result that could not
	// be written down, which a replay cannot hand back.
	Failed    string `json:"failed,omitempty"`
	Retryable bool   `json:"retryable,omitempty"`
}

// journalSummary is what the replay at start did, for the log and the home
// page.
type journalSummary struct {
	Path     string
	Entries  int
	Replayed int
	Refused  int
	// Unfaithful counts the commands whose replay asked for a different
	// number of identities or reads than the first run did.
	Unfaithful int
	From, To   time.Time
}

// errNoRecordedRead is a replayed command asking for a read the first run
// did not make. The replay refuses it rather than reading the outside world.
var errNoRecordedRead = errors.New("localconsole: journal: this replay asked for a read the first run did not make")

// errRecordedFailure is a read the first run made that failed for a reason
// the journal does not name.
var errRecordedFailure = errors.New("localconsole: journal: the first run's read failed")

// journal appends remembered commands and replays them.
type journal struct {
	dir      string
	base     sk.Clock
	log      *slog.Logger
	fallback sk.IdGenerator

	// calls serializes every command the journal sees, recorded or replayed,
	// so that the identities and reads a command makes are attributed to it.
	calls sync.Mutex

	mu       sync.Mutex
	file     *os.File
	seq      uint64
	current  *journalEntry // the command being recorded
	replay   *journalEntry // the command being replayed; Ids and Reads are consumed
	ticks    int64         // clock reads so far in the command being replayed
	diverged bool
}

// openJournal prepares the journal in dir. Nothing is read until the replay.
func openJournal(dir string, base sk.Clock, log *slog.Logger) (*journal, error) {
	if strings.TrimSpace(dir) == "" || base == nil || log == nil {
		return nil, errors.New("localconsole: journal: a directory, a clock and a logger are required")
	}
	if err := os.MkdirAll(filepath.Join(dir, journalReadsDir), 0o700); err != nil {
		return nil, fmt.Errorf("localconsole: journal: %w", err)
	}
	return &journal{dir: dir, base: base, log: log, fallback: sk.RandomIdGenerator{}}, nil
}

func (j *journal) path() string { return filepath.Join(j.dir, journalFileName) }

// close releases the append handle.
func (j *journal) close() error {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.file == nil {
		return nil
	}
	err := j.file.Close()
	j.file = nil
	return err
}

// --- the clock and the identities every stage is given ------------------------

// journalClock reads the machine's clock, except while a remembered command
// is being replayed, when it reads the instant that command was first sent,
// one nanosecond later on each read. The first run's reads inside one command
// were increasing instants too, and the stores order what one command makes
// by the instant it was made at, at nanosecond precision (keygrammar.KeyTime):
// a clock standing still would turn that order into a tie.
type journalClock struct{ j *journal }

func (j *journal) clock() sk.Clock { return journalClock{j: j} }

func (c journalClock) Now() time.Time {
	c.j.mu.Lock()
	defer c.j.mu.Unlock()
	if c.j.replay != nil {
		at := c.j.replay.At.Add(time.Duration(c.j.ticks))
		c.j.ticks++
		return at
	}
	return c.j.base.Now()
}

// journalIds mints random identities and remembers the ones a recorded
// command asked for. While a command is replayed it hands back the ones that
// command was given the first time.
type journalIds struct{ j *journal }

func (j *journal) ids() sk.IdGenerator { return journalIds{j: j} }

func (g journalIds) NewId() string {
	j := g.j
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.replay != nil {
		if len(j.replay.Ids) > 0 {
			id := j.replay.Ids[0]
			j.replay.Ids = j.replay.Ids[1:]
			return id
		}
		j.diverged = true
		return j.fallback.NewId()
	}
	id := j.fallback.NewId()
	if j.current != nil {
		j.current.Ids = append(j.current.Ids, id)
	}
	return id
}

// --- reads from outside the console ------------------------------------------------

// fetcher wraps the Acquire stage's connector.
func (j *journal) fetcher(next acqapp.SourceFetcher) acqapp.SourceFetcher {
	return journaledFetcher{j: j, next: next}
}

type journaledFetcher struct {
	j    *journal
	next acqapp.SourceFetcher
}

func (f journaledFetcher) Fetch(ctx context.Context, scope sk.DataScope, request acqapp.FetchRequest) (acqapp.FetchResult, error) {
	if raw, failure, replaying := f.j.nextRead(readFetch); replaying {
		if failure != nil {
			return acqapp.FetchResult{}, failure
		}
		var result acqapp.FetchResult
		if err := json.Unmarshal(raw, &result); err != nil {
			return acqapp.FetchResult{}, fmt.Errorf("localconsole: journal: a kept read: %w", err)
		}
		return result, nil
	}
	result, err := f.next.Fetch(ctx, scope, request)
	f.j.keepRead(readFetch, result, err)
	return result, err
}

// synthesizer wraps the Review stage's speech synthesizer.
func (j *journal) synthesizer(next cntapp.SpeechSynthesizer) cntapp.SpeechSynthesizer {
	return journaledSynthesizer{j: j, next: next}
}

type journaledSynthesizer struct {
	j    *journal
	next cntapp.SpeechSynthesizer
}

func (s journaledSynthesizer) Synthesize(ctx context.Context, scope sk.DataScope, request cntapp.SynthesisRequest) (cntapp.SynthesisResult, error) {
	if raw, failure, replaying := s.j.nextRead(readSpeech); replaying {
		if failure != nil {
			return cntapp.SynthesisResult{}, failure
		}
		var result cntapp.SynthesisResult
		if err := json.Unmarshal(raw, &result); err != nil {
			return cntapp.SynthesisResult{}, fmt.Errorf("localconsole: journal: a kept rendering: %w", err)
		}
		return result, nil
	}
	result, err := s.next.Synthesize(ctx, scope, request)
	s.j.keepRead(readSpeech, result, err)
	return result, err
}

// keepRead writes down a read the command being recorded made. Outside a
// recorded command, such as a source validation, it keeps nothing.
func (j *journal) keepRead(kind string, result any, failure error) {
	j.mu.Lock()
	recording := j.current != nil
	j.mu.Unlock()
	if !recording {
		return
	}
	read := journalRead{Kind: kind}
	if failure != nil {
		read.Failed, read.Retryable = failureName(failure)
	} else if blob, err := j.keepBlob(result); err != nil {
		j.log.Error("localconsole: journal: a read could not be kept; a replay of this command will be refused", slog.String("error", err.Error()))
		read.Failed = "unkept"
	} else {
		read.Blob = blob
	}
	j.mu.Lock()
	if j.current != nil {
		j.current.Reads = append(j.current.Reads, read)
	}
	j.mu.Unlock()
}

// keepBlob writes a result beside the journal, named by its hash, and
// returns the name.
func (j *journal) keepBlob(result any) (string, error) {
	encoded, err := json.Marshal(result)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(encoded)
	name := hex.EncodeToString(sum[:])
	path := filepath.Join(j.dir, journalReadsDir, name+".json")
	if _, err := os.Stat(path); err == nil {
		return name, nil
	}
	temporary := path + ".partial"
	if err := os.WriteFile(temporary, encoded, 0o600); err != nil {
		return "", err
	}
	if err := os.Rename(temporary, path); err != nil {
		_ = os.Remove(temporary)
		return "", err
	}
	return name, nil
}

// nextRead hands the command being replayed the next read its first run
// made. replaying is false when no command is being replayed, and the caller
// reads the outside world.
func (j *journal) nextRead(kind string) (raw []byte, failure error, replaying bool) {
	j.mu.Lock()
	if j.replay == nil {
		j.mu.Unlock()
		return nil, nil, false
	}
	if len(j.replay.Reads) == 0 || j.replay.Reads[0].Kind != kind {
		j.diverged = true
		j.mu.Unlock()
		return nil, errNoRecordedRead, true
	}
	read := j.replay.Reads[0]
	j.replay.Reads = j.replay.Reads[1:]
	j.mu.Unlock()
	if read.Failed != "" {
		return nil, failureFrom(kind, read), true
	}
	raw, err := os.ReadFile(filepath.Join(j.dir, journalReadsDir, read.Blob+".json"))
	if err != nil {
		return nil, fmt.Errorf("localconsole: journal: a kept read is missing: %w", err), true
	}
	if sum := sha256.Sum256(raw); hex.EncodeToString(sum[:]) != read.Blob {
		return nil, errors.New("localconsole: journal: a kept read no longer matches its hash"), true
	}
	return raw, nil, true
}

// failureName is how a refused read is written down: the connector's own
// reason when it gave one, the one speech refusal the use case tells apart,
// and "other" for the rest.
func failureName(err error) (string, bool) {
	var fetchErr *acqapp.FetchError
	if errors.As(err, &fetchErr) {
		return string(fetchErr.Reason), fetchErr.Retryable
	}
	if errors.Is(err, cntapp.ErrUnsupportedVoice) {
		return "unsupported_voice", false
	}
	return "other", false
}

// failureFrom is the refusal a replayed read meets: the one the first run met.
func failureFrom(kind string, read journalRead) error {
	switch {
	case read.Failed == "unkept":
		return errors.New("localconsole: journal: the first run's read was not kept")
	case kind == readSpeech && read.Failed == "unsupported_voice":
		return cntapp.ErrUnsupportedVoice
	case kind == readFetch && read.Failed != "other":
		return acqapp.NewFetchError(acqapp.FetchReason(read.Failed), read.Retryable, nil)
	}
	return errRecordedFailure
}

// --- recording ------------------------------------------------------------------------

// journalKeeps reports whether a command a page sends is one the journal keeps:
// a write to a /v1 route. A tenant selection is the operator choosing where
// to look, and a source validation reads a source and persists nothing;
// neither changes a store, and replaying the second would read the source
// again.
func journalKeeps(method, path string) bool {
	switch method {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
	default:
		return false
	}
	if !strings.HasPrefix(path, "/v1/") {
		return false
	}
	if path == tminbound.SessionTenantSelectionsPath || strings.HasSuffix(path, "/sources/validations") {
		return false
	}
	return true
}

// record runs one command and remembers it if a route accepted it. A refusal
// changed nothing and is not remembered.
func (j *journal) record(entry journalEntry, do func() reply) reply {
	j.calls.Lock()
	defer j.calls.Unlock()
	j.mu.Lock()
	entry.At = j.base.Now()
	j.current = &entry
	j.mu.Unlock()

	rep := do()

	j.mu.Lock()
	j.current = nil
	j.mu.Unlock()
	if !rep.OK() {
		return rep
	}
	if entry.Subject == "" {
		j.log.Warn("localconsole: journal: an accepted command named no operator and is not remembered", slog.String("path", entry.Path))
		return rep
	}
	if err := j.append(&entry); err != nil {
		j.log.Error("localconsole: journal: an accepted command could not be remembered", slog.String("path", entry.Path), slog.String("error", err.Error()))
	}
	return rep
}

// append writes one entry and makes it durable before the page answers.
func (j *journal) append(entry *journalEntry) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.file == nil {
		file, err := os.OpenFile(j.path(), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			return err
		}
		j.file = file
	}
	j.seq++
	entry.Seq = j.seq
	line, err := json.Marshal(entry)
	if err != nil {
		return err
	}
	if _, err := j.file.Write(append(line, '\n')); err != nil {
		return err
	}
	return j.file.Sync()
}

// journaled runs one command a page makes under the journal when the console
// keeps one, naming the operator who sent it. Without a journal it just runs.
func (c *Console) journaled(r *http.Request, entry journalEntry, do func() reply) reply {
	if c.journal == nil {
		return do()
	}
	entry.Subject = c.operators.subject(r)
	return c.journal.record(entry, do)
}

// --- replaying ------------------------------------------------------------------------

// relayReplayer is the part of the Relay stage a replay presses.
type relayReplayer interface {
	// extendHorizon moves the first day bucket the relay reads back to the
	// first remembered command, whose facts are stamped with its instant.
	extendHorizon(since time.Time)
	// replayPress presses the relay for a tenant under a credential.
	replayPress(c *Console, credential, tenant string) reply
}

// replayObserver is a stage that keeps a page-side memory of what its routes
// answered, which a replay rebuilds from the routes' answers.
type replayObserver interface {
	replayed(entry journalEntry, rep reply)
}

// load reads every remembered command. A torn last line, from a process that
// stopped mid-write, is cut off; anything else unreadable stops the start,
// because a journal the console cannot read is one it would silently forget.
// The whole file is read before anything is cut, so no handle is open on it
// while it is truncated.
func (j *journal) load() ([]journalEntry, error) {
	raw, err := os.ReadFile(j.path())
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var entries []journalEntry
	good := 0
	for line := 1; good < len(raw); line++ {
		end := bytes.IndexByte(raw[good:], '\n')
		if end < 0 {
			j.log.Warn("localconsole: journal: cutting off a torn last line", slog.Int("line", line))
			if err := os.Truncate(j.path(), int64(good)); err != nil {
				return nil, err
			}
			break
		}
		if end+1 > maxJournalLine {
			return nil, fmt.Errorf("line %d is longer than a remembered command can be", line)
		}
		var entry journalEntry
		if err := json.Unmarshal(raw[good:good+end], &entry); err != nil {
			return nil, fmt.Errorf("line %d: %w", line, err)
		}
		entries = append(entries, entry)
		good += end + 1
	}
	return entries, nil
}

// unreplayable says why an entry cannot be re-sent faithfully by this
// console, or "".
func (c *Console) unreplayable(entry journalEntry, previous, now time.Time) string {
	switch {
	case entry.At.IsZero() || entry.At.Before(previous):
		return "its instant is out of order"
	case entry.At.After(now.Add(journalSkew)):
		return "its instant is after this machine's clock"
	case !contains(c.operators.subjects, entry.Subject):
		return "it names a subject this console was not started with"
	}
	switch entry.Kind {
	case entryRoute:
		if !journalKeeps(entry.Method, entry.Path) {
			return "it is not a command the journal keeps"
		}
	case entryRelay:
		if !contains(c.operators.tenants, entry.Tenant) {
			return "it presses the relay for a tenant this console was not started with"
		}
	default:
		return "its kind is unknown"
	}
	return ""
}

// replayJournal re-sends every remembered command, in order, before the
// console serves a page. A command a route refuses this time is logged and
// counted, and the replay goes on: the next one may not depend on it. An
// entry this console cannot re-send faithfully — one naming an operator it
// was not started with, or out of order — stops the start with the reason,
// because replaying past it would build a state nobody made.
func (c *Console) replayJournal(ctx context.Context) (journalSummary, error) {
	j := c.journal
	summary := journalSummary{Path: j.path()}
	entries, err := j.load()
	if err != nil {
		return summary, fmt.Errorf("localconsole: the journal at %s cannot be read: %w; move it aside, or run make run-local-reset to start empty", j.path(), err)
	}
	summary.Entries = len(entries)
	if len(entries) == 0 {
		return summary, nil
	}
	summary.From, summary.To = entries[0].At, entries[len(entries)-1].At

	var relay relayReplayer
	var observers []replayObserver
	for _, s := range c.stages {
		if r, ok := s.(relayReplayer); ok {
			relay = r
		}
		if o, ok := s.(replayObserver); ok {
			observers = append(observers, o)
		}
	}
	if relay != nil {
		relay.extendHorizon(entries[0].At)
	}

	now := j.base.Now()
	var previous time.Time
	for _, entry := range entries {
		if reason := c.unreplayable(entry, previous, now); reason != "" {
			return summary, fmt.Errorf("localconsole: the journal at %s cannot be replayed past command %d: %s; move it aside, or run make run-local-reset to start empty", j.path(), entry.Seq, reason)
		}
		previous = entry.At
		rep, faithful := j.replaying(entry, func() reply { return c.resend(ctx, entry, relay) })
		if !faithful {
			summary.Unfaithful++
			j.log.Warn("localconsole: journal: a replayed command asked for different identities or reads than the first run", slog.Uint64("seq", entry.Seq), slog.String("path", entry.Path))
		}
		if !rep.OK() {
			summary.Refused++
			j.log.Warn("localconsole: journal: a remembered command was refused on replay",
				slog.Uint64("seq", entry.Seq), slog.String("kind", entry.Kind), slog.String("path", entry.Path),
				slog.Int("status", rep.Status), slog.String("code", rep.Code))
			continue
		}
		summary.Replayed++
		for _, o := range observers {
			o.replayed(entry, rep)
		}
	}
	j.mu.Lock()
	j.seq = entries[len(entries)-1].Seq
	j.mu.Unlock()
	return summary, nil
}

// replaying runs one remembered command with the clock at its instant and
// its identities and reads queued, and reports whether it consumed exactly
// the identities and reads its first run did.
func (j *journal) replaying(entry journalEntry, do func() reply) (reply, bool) {
	j.calls.Lock()
	defer j.calls.Unlock()
	cursor := entry
	cursor.Ids = append([]string(nil), entry.Ids...)
	cursor.Reads = append([]journalRead(nil), entry.Reads...)
	j.mu.Lock()
	j.replay, j.ticks, j.diverged = &cursor, 0, false
	j.mu.Unlock()

	rep := do()

	j.mu.Lock()
	faithful := !j.diverged && len(cursor.Ids) == 0 && len(cursor.Reads) == 0
	j.replay = nil
	j.mu.Unlock()
	return rep, faithful
}

// resend re-sends one remembered command under a credential minted, at the
// command's instant, for the subject who sent it.
func (c *Console) resend(ctx context.Context, entry journalEntry, relay relayReplayer) reply {
	credential, err := c.operators.mint(entry.Subject)
	if err != nil {
		return reply{Status: http.StatusInternalServerError, Code: "internal_error", Message: "a replay credential could not be minted"}
	}
	switch entry.Kind {
	case entryRelay:
		if relay == nil {
			return reply{Status: http.StatusNotFound, Code: "not_found", Message: "this console has no relay to press"}
		}
		return relay.replayPress(c, credential, entry.Tenant)
	default:
		return c.send(ctx, credential, entry.Method, entry.Path, entry.Body)
	}
}
