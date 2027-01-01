package theme

import (
	"fmt"
	"html/template"
	"strings"
)

// GalleryHTML renders docs/themes.html: one card per built-in theme, grouped
// in picker order, each a mini TUI painted in that palette. The page is
// self-contained (inline CSS, no scripts, no network). Regenerate it with
// `go run ./internal/theme/cmd/gallery`.
func GalleryHTML() string {
	type card struct {
		Theme
		Label, Group, Source, License string
		Vars                          template.CSS
		Contrast                      string
	}
	type group struct {
		Name  string
		Cards []card
	}
	var groups []group
	idx := map[string]int{}
	for _, g := range Groups {
		idx[g] = len(groups)
		groups = append(groups, group{Name: g})
	}
	total := 0
	for _, th := range Builtins() {
		info, _ := InfoFor(th.Name)
		var vars []string
		for _, kv := range [][2]string{
			{"bg", th.Bg}, {"bg2", th.Bg2}, {"fg", th.Fg}, {"dim", th.Dim}, {"faint", th.Faint}, {"acc", th.Acc},
			{"acc2", th.Acc2}, {"warn", th.Warn}, {"bad", th.Bad}, {"ok", th.Ok}, {"you", th.You}, {"sel", th.Sel},
		} {
			if !hexColor.MatchString(kv[1]) { // never trust a color into CSS
				kv[1] = "#ff00ff"
			}
			vars = append(vars, "--"+kv[0]+":"+kv[1])
		}
		c := card{
			Theme: th, Label: th.Label(), Group: info.Group, Source: info.Source, License: info.License,
			Vars: template.CSS(strings.Join(vars, ";")),
			Contrast: fmt.Sprintf("fg %.1f:1 · dim %.1f:1 · acc %.1f:1",
				contrastRatio(th.Fg, th.Bg), contrastRatio(th.Dim, th.Bg), contrastRatio(th.Acc, th.Bg)),
		}
		g := &groups[idx[info.Group]] // tests guarantee every group is known
		g.Cards = append(g.Cards, c)
		total++
	}
	var b strings.Builder
	if err := galleryTmpl.Execute(&b, map[string]any{"Groups": groups, "Total": total}); err != nil {
		panic(err) // static template and data: a failure is a programming error
	}
	return b.String()
}

var galleryTmpl = template.Must(template.New("gallery").Parse(`<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>orca-tui themes</title>
<style>
  :root{color-scheme:dark}
  body{margin:0;padding:24px 28px 48px;background:#101114;color:#d6d6d6;font:14px/1.45 -apple-system,BlinkMacSystemFont,"Segoe UI",sans-serif}
  h1{font-size:20px;margin:0 0 4px}
  .lead{color:#9a9a9a;margin:0 0 8px}
  h2{font-size:15px;margin:28px 0 10px;color:#e8e8e8;border-bottom:1px solid #2a2b30;padding-bottom:6px}
  h2 small{color:#8a8a8a;font-weight:400}
  .grid{display:grid;grid-template-columns:repeat(auto-fill,minmax(400px,1fr));gap:16px}
  .card{background:#17181c;border:1px solid #2a2b30;border-radius:10px;padding:10px 12px 12px}
  .card header{display:flex;align-items:baseline;gap:10px;flex-wrap:wrap}
  .card header b{font-size:14px}
  .card header code{color:#c8c8c8;background:#222329;padding:1px 6px;border-radius:4px;font-size:12px}
  .meta{color:#8d8d8d;font-size:11.5px;margin:3px 0 8px}
  .sw{display:flex;gap:3px;margin:0 0 8px}
  .sw i{flex:1;height:10px;border-radius:2px}

  .tui{background:var(--bg);color:var(--fg);font:11px/1.45 ui-monospace,"SF Mono",Menlo,Consolas,monospace;border-radius:6px;padding:6px;overflow:hidden}
  .panes{display:grid;grid-template-columns:112px 1fr;gap:4px}
  .pane{position:relative;border:1px solid var(--faint);border-radius:5px;padding:12px 6px 6px;min-height:150px}
  .pane.focus{border-color:var(--acc)}
  .card[data-border=rounded] .pane{border-radius:5px}
  .card[data-border=straight] .pane{border-radius:0}
  .card[data-border=double] .pane{border-style:double;border-width:3px;border-radius:0}
  .card[data-border=thick] .pane{border-width:2px;border-radius:0}
  .card[data-border=ascii] .pane{border-style:dashed;border-radius:0}
  .ttl{position:absolute;top:-8px;left:7px;background:var(--bg);padding:0 4px;color:var(--dim)}
  .focus .ttl{color:var(--acc);font-weight:700}
  .row{display:flex;gap:5px;align-items:center;padding:0 3px;border-radius:3px;white-space:nowrap}
  .row.sel{background:var(--sel)}
  .row.chat{padding-left:16px;color:var(--dim)}
  .badge{margin-left:auto;color:var(--warn);font-weight:700}
  .c-ok{color:var(--ok)} .c-warn{color:var(--warn)} .c-bad{color:var(--bad)} .c-dim{color:var(--dim)} .c-acc{color:var(--acc)}
  .msg{margin:0 0 6px;padding-left:6px;border-left:2px solid var(--faint)}
  .msg .who{font-weight:700}
  .msg.you{border-left-color:var(--you)} .msg.you .who{color:var(--you)} .msg.you .txt{color:var(--you)}
  .msg.bot .who{color:var(--acc)}
  .msg code{color:var(--acc2);background:var(--bg2);padding:0 3px}
  .msg h4{margin:0;color:var(--acc2);font-size:11px}
  .need{border:1px dashed var(--warn);border-radius:4px;padding:3px 6px;margin:4px 0}
  .need h5{margin:0;color:var(--warn);font-size:11px}
  .need b{color:var(--acc)}
  .input{border-top:1px solid var(--faint);margin-top:6px;padding-top:3px;display:flex;gap:6px}
  .input .p{color:var(--acc);font-weight:700}
  .input .mode{margin-left:auto;color:var(--dim)}
  .usage{display:flex;gap:10px;align-items:center;white-space:nowrap;overflow:hidden;margin-top:5px;padding:0 3px;font-size:10px}
  .usage .nm{color:var(--dim)}
  .bar{display:inline-flex;gap:1px;margin:0 3px}
  .bar i{width:3px;height:7px;background:var(--faint);border-radius:1px}
  .bar i.f{background:var(--ok)} .bar.w i.f{background:var(--warn)} .bar.b i.f{background:var(--bad)}
  .pct{font-weight:700} .w .pct{color:var(--warn)} .b .pct{color:var(--bad)}
  .usage .upd{margin-left:auto;color:var(--dim)}
  .status{display:flex;margin-top:5px;background:var(--bg2);border-radius:4px;overflow:hidden;white-space:nowrap}
  .status span{padding:1px 8px}
  .status .s{background:var(--acc);color:var(--bg);font-weight:700}
  .status .win{color:var(--dim)} .status .win.on{color:var(--acc);font-weight:700}
  .status .r{margin-left:auto;color:var(--dim)}
</style>
</head>
<body>
<h1>orca-tui themes</h1>
<p class="lead">{{.Total}} built-in themes. Set one with <code>theme = "&lt;id&gt;"</code> in <code>~/.config/orca-tui/config.toml</code>, run with <code>--theme &lt;id&gt;</code>, or press <code>t</code> for the picker.</p>
<p class="lead">Each card shows fg, dim and accent contrast against the background (WCAG 2; 4.5:1 is AA for text, 7:1 AAA), and the theme's border style (rounded, straight, double, thick or ascii).</p>
{{range .Groups}}
<h2>{{.Name}} <small>· {{len .Cards}}</small></h2>
<div class="grid">
{{- range .Cards}}
<article class="card" data-theme="{{.Name}}" data-border="{{.Border}}">
  <header><b>{{.Label}}</b><code>theme = "{{.Name}}"</code></header>
  <div class="meta">{{.Group}} · {{.License}} · {{.Source}}<br>{{.Contrast}} · border {{.Border}}</div>
  <div class="sw" style="{{.Vars}}" title="bg bg2 fg dim faint acc acc2 warn bad ok you sel">
    <i style="background:var(--bg)"></i><i style="background:var(--bg2)"></i><i style="background:var(--fg)"></i><i style="background:var(--dim)"></i><i style="background:var(--faint)"></i><i style="background:var(--acc)"></i><i style="background:var(--acc2)"></i><i style="background:var(--warn)"></i><i style="background:var(--bad)"></i><i style="background:var(--ok)"></i><i style="background:var(--you)"></i><i style="background:var(--sel)"></i>
  </div>
  <div class="tui" style="{{.Vars}}">
    <div class="panes">
      <div class="pane side"><span class="ttl">bots</span>
        <div class="row sel"><span class="c-ok">●</span>Pluto</div>
        <div class="row chat">Home</div>
        <div class="row"><span class="c-warn">◐</span>Andromeda<span class="badge">1</span></div>
        <div class="row"><span class="c-dim">○</span>Mercury</div>
        <div class="row"><span class="c-dim">○</span>Comet</div>
      </div>
      <div class="pane focus"><span class="ttl">pluto · chat</span>
        <div class="msg you"><div class="who">you</div><div class="txt">Is the garden plan ready?</div></div>
        <div class="msg bot"><div class="who">pluto</div><div class="txt"><h4>## Status</h4>Tests pass. Run <code>go test ./...</code> first.</div></div>
        <div class="need"><h5>⚑ NEEDS YOU · 1</h5><b>1</b> Ship it (recommended) <b>2</b> Not yet</div>
        <div class="input"><span class="p">›</span><span class="c-dim">i to write…</span><span class="mode">NORMAL</span></div>
      </div>
    </div>
    <div class="usage">
      <span><span class="nm">Claude</span><span class="bar"><i class="f"></i><i class="f"></i><i class="f"></i><i class="f"></i><i></i><i></i><i></i><i></i></span><span class="pct">50%</span></span>
      <span class="w"><span class="nm">Gemini</span><span class="bar w"><i class="f"></i><i class="f"></i><i class="f"></i><i class="f"></i><i class="f"></i><i class="f"></i><i></i><i></i></span><span class="pct">75%</span></span>
      <span class="b"><span class="nm">Codex</span><span class="bar b"><i class="f"></i><i class="f"></i><i class="f"></i><i class="f"></i><i class="f"></i><i class="f"></i><i class="f"></i><i></i></span><span class="pct">95%</span></span>
      <span class="upd">5h · 9m ago</span>
    </div>
    <div class="status"><span class="s">orca</span><span class="win">0:bots</span><span class="win on">1:chat*</span><span class="win">2:home</span><span class="r">^b prefix · ? help</span></div>
  </div>
</article>
{{- end}}
</div>
{{end}}
<p class="lead" style="margin-top:32px">Generated from internal/theme by <code>go run ./internal/theme/cmd/gallery</code>. Do not edit by hand.</p>
</body>
</html>
`))
