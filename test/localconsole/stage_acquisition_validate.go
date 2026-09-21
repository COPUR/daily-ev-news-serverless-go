package main

// The validation screen: the one page in this console that makes the platform
// read a host an operator typed. It renders the outcome — readable or refused
// — on the page itself rather than on the refusal page, because here the
// outcome is the content and not an interruption of it.

const acquireValidateTemplates = `
{{define "acquire_validate"}}{{template "layout_head" .}}
<h1>Validate a source</h1>
<p class="muted">This reads the endpoint now, over the same client a collection would use, and creates nothing. Correct what it reports, then <a href="/acquire">register the source</a>. <a href="/acquire">Back to sources</a></p>
<form method="post" action="/acquire/validate" class="panel">
<label>Endpoint <input name="endpoint" value="{{.Data.Endpoint}}" placeholder="https://example.org/feed.xml" required></label>
<label>Method
<select name="method">{{range .Data.Methods}}<option value="{{.}}"{{if eq . $.Data.Method}} selected{{end}}>{{.}}</option>{{end}}</select>
</label>
<label>User agent <input name="userAgent" value="{{.Data.UserAgent}}" required></label>
<p class="muted">The user agent is a promise to the source, not a disguise: it names this platform and where to complain. Only <span class="id">feed</span> is implemented; a scrape needs a robots.txt decision no connector makes yet.</p>
<div class="verbs"><button class="primary">Validate source</button></div>
</form>

{{if .Data.Ran}}
{{with .Data.Refusal}}
<div class="refusal">
<p><strong>{{.Copy}}</strong></p>
<p>The route answered <span class="id">{{.Status}}</span> with code <span class="code">{{.Code}}</span>: <em>{{.Message}}</em></p>
</div>
{{else}}
{{if .Data.Result.Readable}}
<div class="ok">The source was read. {{.Data.Result.ItemCount}} item{{if ne .Data.Result.ItemCount 1}}s{{end}} could be collected from it.</div>
{{end}}
{{range .Data.Result.Warnings}}<div class="harness-only">{{.}}</div>{{end}}
{{if .Data.Result.Items}}
<table>
<tr><th>Identifier the source minted</th><th>Title</th><th>Published</th><th>Body</th></tr>
{{range .Data.Result.Items}}<tr>
<td class="id">{{.SourceItemId}}</td>
<td>{{.Title}}{{with .Link}} <a href="{{.}}" rel="nofollow noreferrer">link</a>{{end}}</td>
<td class="muted">{{if .PublishedAt.IsZero}}not stated{{else}}{{.PublishedAt.Format "2006-01-02 15:04"}}{{end}}</td>
<td class="muted">{{.BodyBytes}} bytes</td>
</tr>{{end}}
</table>
<p class="muted">The bodies are not shown. A preview that rendered them would be the first thing in this platform to interpret bytes it does not trust; a collection stores them, hashes them and leaves them closed.</p>
{{else}}
<div class="empty">Nothing collectable. The source answered, and no item carried an identifier this connector could use.</div>
{{end}}
{{end}}
{{end}}
{{template "layout_foot" .}}{{end}}
`
