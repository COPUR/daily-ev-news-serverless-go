package main

// The pages, as Go source so that the artifact gate reads them as text and
// nothing needs a new file suffix admitted. No script anywhere: the CSP the
// console sends allows none, and a page that needed one would be a page that
// had stopped acting through the routes.
const templates = `
{{define "layout_head"}}<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{.Title}} · local operator console</title>
<style>
:root { color-scheme: light dark; --fg: #1a1a1a; --bg: #fafafa; --muted: #5c5c5c; --line: #d9d9d9; --accent: #1f5fbf; --warn-bg: #fff4d6; --warn-fg: #6b4a00; --bad-bg: #fde8e8; --bad-fg: #7a1c1c; --ok-bg: #e6f4ea; --ok-fg: #1d5c2e; }
@media (prefers-color-scheme: dark) { :root { --fg: #ececec; --bg: #131313; --muted: #a8a8a8; --line: #333; --accent: #7fb0ff; --warn-bg: #3a2f10; --warn-fg: #ffd98a; --bad-bg: #3a1717; --bad-fg: #ff9e9e; --ok-bg: #12301b; --ok-fg: #9fe0b1; } }
* { box-sizing: border-box; }
body { margin: 0; font: 15px/1.5 system-ui, -apple-system, "Segoe UI", sans-serif; color: var(--fg); background: var(--bg); }
header.harness { background: var(--warn-bg); color: var(--warn-fg); padding: 6px 16px; font-size: 13px; border-bottom: 1px solid var(--line); }
header.acting { display: flex; gap: 16px; align-items: baseline; padding: 10px 16px; border-bottom: 1px solid var(--line); flex-wrap: wrap; }
header.acting .who { font-weight: 600; }
header.acting .none { color: var(--bad-fg); }
nav.stages { display: flex; gap: 2px; padding: 0 16px; border-bottom: 1px solid var(--line); overflow-x: auto; }
nav.stages a { padding: 10px 12px; text-decoration: none; color: var(--muted); border-bottom: 2px solid transparent; white-space: nowrap; }
nav.stages a.current { color: var(--fg); border-bottom-color: var(--accent); }
main { padding: 16px; max-width: 1100px; }
h1 { font-size: 22px; margin: 0 0 4px; } h2 { font-size: 17px; margin: 24px 0 8px; }
p.muted, span.muted, td.muted { color: var(--muted); }
table { border-collapse: collapse; width: 100%; margin: 8px 0 16px; }
th, td { text-align: left; padding: 6px 8px; border-bottom: 1px solid var(--line); vertical-align: top; }
th { font-size: 12px; text-transform: uppercase; letter-spacing: .04em; color: var(--muted); }
code, .id { font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 13px; }
.state { display: inline-block; padding: 1px 8px; border-radius: 10px; font-size: 12px; border: 1px solid var(--line); }
form.inline { display: inline; }
button { font: inherit; padding: 5px 10px; border: 1px solid var(--line); border-radius: 6px; background: transparent; color: var(--fg); cursor: pointer; }
button.primary { border-color: var(--accent); color: var(--accent); }
fieldset { border: 1px solid var(--line); border-radius: 8px; padding: 12px 16px; margin: 12px 0; }
legend { padding: 0 6px; color: var(--muted); font-size: 13px; }
label { display: block; margin: 6px 0; } input, textarea, select { font: inherit; width: 100%; max-width: 640px; padding: 6px 8px; border: 1px solid var(--line); border-radius: 6px; background: transparent; color: var(--fg); }
input[type=checkbox] { width: auto; margin: 0; }
label.check { display: inline-flex; align-items: center; gap: 6px; margin: 2px 14px 2px 0; padding: 2px 0; }
textarea { min-height: 120px; }
.refusal { background: var(--bad-bg); color: var(--bad-fg); border-radius: 8px; padding: 12px 16px; margin: 12px 0; }
.refusal .code { font-family: ui-monospace, monospace; }
.empty { padding: 24px; border: 1px dashed var(--line); border-radius: 8px; color: var(--muted); }
.verbs { display: flex; gap: 8px; flex-wrap: wrap; margin: 8px 0; }
.panel { border: 1px solid var(--line); border-radius: 8px; padding: 12px 16px; margin: 12px 0; }
.ok { background: var(--ok-bg); color: var(--ok-fg); padding: 8px 12px; border-radius: 8px; margin: 8px 0; }
.harness-only { background: var(--warn-bg); color: var(--warn-fg); border: 1px solid var(--line); border-radius: 8px; padding: 12px 16px; margin: 12px 0; }
</style>
</head>
<body>
<header class="harness">{{.Harness}}</header>
<header class="acting">
  {{if .Operator.Selected}}<span class="who">Acting as <code>{{.Operator.Subject}}</code></span><span>in tenant <code>{{.Operator.Tenant}}</code></span>
  <form class="inline" method="post" action="/console/operator/clear"><button>Change operator</button></form>
  {{else}}<span class="none">No operator selected.</span> <a href="/console/operator">Pick one</a>{{end}}
</header>
<nav class="stages">
  <a href="/"{{if not .Stage}} class="current"{{end}}>Pipeline</a>
  {{range .Stages}}<a href="/{{.Slug}}"{{if .Current}} class="current"{{end}}>{{.Name}}</a>{{end}}
</nav>
<main>{{end}}

{{define "layout_foot"}}</main>
</body>
</html>{{end}}

{{define "home"}}{{template "layout_head" .}}
<h1>The pipeline</h1>
<p class="muted">Each stage is a bounded context reached through its real <code>/v1</code> routes. What you can do on a page is what the route would allow; what you cannot is not shown.</p>
<table>
<tr><th>Stage</th><th>What it does</th></tr>
{{range .Stages}}<tr><td><a href="/{{.Slug}}">{{.Name}}</a></td><td class="muted">{{.Summary}}</td></tr>{{end}}
</table>
{{with .Data}}<div class="ok">This console remembers. Every command a route accepts, and every relay press, is kept in <code>{{.Path}}</code> and replayed through the same routes at the next start.{{if .Entries}} At this start it replayed {{.Replayed}} of {{.Entries}} remembered command(s), first sent between {{.From.Format "2006-01-02 15:04:05Z07:00"}} and {{.To.Format "2006-01-02 15:04:05Z07:00"}}{{if .Refused}}; {{.Refused}} were refused this time and are in the console's log{{end}}.{{end}} A replay never reads a source or calls a model again. <code>make run-local-reset</code> starts the console empty.</div>{{end}}
{{if not .Operator.Selected}}<p><a href="/console/operator">Pick an operator</a> to act. Reads and commands both need one: a route with no verified principal answers <code>401 unauthenticated</code>.</p>{{end}}
{{template "layout_foot" .}}{{end}}

{{define "operator"}}{{template "layout_head" .}}
<h1>Operator</h1>
<p class="muted">The console mints a local development credential (ADR-0029) for a subject the process was started with. It names a subject and a session and confers no authority: whether that subject may act in the tenant you pick, and with which grants, is Tenant Management's answer on every request.</p>
{{with .Data}}<div class="refusal">{{.}}</div>{{end}}
<form method="post" action="/console/operator">
<fieldset><legend>Who</legend>
<label>Subject <select name="subject">{{range .Operator.Subjects}}<option value="{{.}}">{{.}}</option>{{end}}</select></label>
<label>Tenant <select name="tenant">{{range .Operator.Tenants}}<option value="{{.}}">{{.}}</option>{{end}}</select></label>
</fieldset>
<button class="primary">Act as this operator</button>
</form>
{{template "layout_foot" .}}{{end}}

{{define "review_list"}}{{template "layout_head" .}}
<h1>Review</h1>
<p class="muted">{{.Stage.Summary}}</p>
{{with .Data.Notice}}<div class="ok">{{.}}</div>{{end}}
<nav class="stages">{{range .Data.States}}<a href="/review?state={{.}}"{{if eq . $.Data.State}} class="current"{{end}}>{{.}}</a>{{end}}</nav>
{{if .Data.Items}}
<table>
<tr><th>Article</th><th>Headline</th><th>Locale</th><th>State</th><th>Version</th><th>Revision</th></tr>
{{range .Data.Items}}<tr>
<td><a class="id" href="/review/{{.ArticleId}}">{{.ArticleId}}</a></td>
<td>{{.Headline}}</td><td class="muted">{{.Locale}}</td>
<td><span class="state">{{.State}}</span></td><td>{{.Version}}</td><td>{{.CurrentRevision}}</td>
</tr>{{end}}
</table>
{{else}}<div class="empty">No articles in <span class="state">{{.Data.State}}</span> for this tenant. An article reaches this state only through the transitions the table allows; nothing is placed here directly.</div>{{end}}
{{if .Data.Draftable}}
<h2>Draft an article</h2>
<form method="post" action="/review/draft">
<fieldset><legend>A new draft, 201 on success</legend>
<label>Article id <span class="muted">(optional; the route mints one)</span> <input name="articleId" placeholder="art_ followed by 22 characters of 0-9 a-z without i, l, o, u"></label>
<label>Headline <input name="headline" required></label>
<label>Locale <span class="muted">(en or tr: an allowlist, not a free-text tag)</span> <input name="locale" value="en" required></label>
<label>Body <textarea name="body" required></textarea></label>
</fieldset>
<button class="primary">Create draft</button>
</form>
{{end}}
{{template "layout_foot" .}}{{end}}

{{define "review_detail"}}{{template "layout_head" .}}
{{$a := .Data.Article}}
<h1>{{$a.Headline}}</h1>
<p><span class="id">{{$a.ArticleId}}</span> · <span class="state">{{$a.State}}</span> · version {{$a.Version}} · revision {{$a.CurrentRevision}} of {{$a.RevisionCount}} · <span class="muted">{{$a.Locale}}</span></p>
{{with .Data.Notice}}<div class="ok">{{.}}</div>{{end}}
<div class="panel">
<p class="muted">Content hash <code>{{$a.ContentHash}}</code>{{if $a.Approved}} · approved{{if $a.ApprovedAt}} at {{$a.ApprovedAt}}{{end}}{{end}}{{if $a.Published}} · publication accepted{{if $a.PublishedAt}} at {{$a.PublishedAt}}{{end}}{{end}}{{if $a.CoverAsset}} · cover <code>{{$a.CoverAsset}}</code>{{end}}</p>
{{if .Data.Revisable}}
<form method="post" action="/review/{{$a.ArticleId}}/revise">
<input type="hidden" name="expectedVersion" value="{{$a.Version}}">
<label>Headline <input name="headline" value="{{$a.Headline}}" required></label>
<label>Locale <input name="locale" value="{{$a.Locale}}" required></label>
<label>Body <textarea name="body" required>{{$a.Body}}</textarea></label>
<button>Save as a new revision</button>
</form>
{{else}}
<p class="muted">The text is read-only: only a draft can be revised, and this article is <span class="state">{{$a.State}}</span>. A published article that needs changing gets a new revision with its own provenance; it is never edited in place.</p>
<pre style="white-space: pre-wrap">{{$a.Body}}</pre>
{{end}}
</div>

<p><a href="/review/{{$a.ArticleId}}/reader">Audio reader (sesli okuma)</a> <span class="muted">— spoken renderings of an approved revision, made by a local speech model; a person listens and accepts or rejects each one.</span></p>

<h2>What can happen next</h2>
{{if .Data.Verbs}}
<p class="muted">These are the transitions the table allows from <span class="state">{{$a.State}}</span>. An action the route would refuse is not offered.</p>
{{range .Data.Verbs}}
<form method="post" action="/review/{{$a.ArticleId}}/{{.Action}}" class="panel">
<input type="hidden" name="expectedVersion" value="{{$a.Version}}">
<strong>{{if .Label}}{{.Label}}{{else}}{{.Action}}{{end}}</strong> <span class="muted">→ {{.To}}</span>
{{if eq .Action "reject"}}<label>Reason <input name="reason" required></label>{{end}}
{{if eq .Action "approve"}}
<label>Revision <input name="revision" value="{{$a.CurrentRevision}}" readonly></label>
<label>Content hash <input name="contentHash" value="{{$a.ContentHash}}" readonly></label>
<label>Validated cover asset <input name="coverAsset" placeholder="a cover asset Media has validated" required></label>
<p class="muted">An approval binds this exact revision and hash and needs a validated cover; without one the route answers <code>cover_asset_required</code>.</p>
{{end}}
{{if eq .Action "publish"}}<label>Publish at (RFC 3339, at or after the approval) <input name="publishAt" value="{{$.Data.Now}}"></label>
<p class="muted">The route answers <code>202 Accepted</code>: a receipt of committed intent, not a claim that anything was posted.</p>{{end}}
{{if eq .Action "archive"}}<p class="muted">Terminal. An archived article gets no verbs at all.</p>{{end}}
<button class="primary">{{if .Label}}{{.Label}}{{else}}{{.Action}}{{end}}</button>
</form>
{{end}}
{{else}}<div class="empty">Nothing. <span class="state">{{$a.State}}</span> is terminal; the table allows no transition from it.</div>{{end}}
<p><a href="/review?state={{$a.State}}">Back to {{$a.State}}</a></p>
{{template "layout_foot" .}}{{end}}

{{define "refusal"}}{{template "layout_head" .}}
<h1>Refused</h1>
<div class="refusal">
<p><strong>{{.Refusal.Copy}}</strong></p>
<p>The route answered <code>{{.Refusal.Status}}</code> with code <span class="code">{{.Refusal.Code}}</span>: <em>{{.Refusal.Message}}</em></p>
</div>
{{if .Refusal.Path}}<p><a href="{{.Refusal.Path}}">Back</a></p>{{end}}
{{template "layout_foot" .}}{{end}}
`
