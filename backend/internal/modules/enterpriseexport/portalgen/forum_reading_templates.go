package portalgen

// The publication page shared by every portal language. The head, the header
// and the breadcrumbs belong to the page shell around it.
const forumReadingTemplates = `
{{define "forumOtherPosts"}}<ul class="post-list">{{range .}}
      <li><a href="{{.Href}}">
        <span class="post-list-category">{{.Category}}</span>
        <strong{{with .Language}} lang="{{.}}"{{end}}>{{.Title}}</strong>{{if .Note}}
        <span class="post-list-note">{{.Note}}</span>{{end}}
      </a></li>{{end}}
    </ul>{{end}}

{{define "forumReading"}}
  <div class="post-bar">
    <a class="post-back" href="{{.BackHref}}"><svg viewBox="0 0 24 24" aria-hidden="true"><path d="M19 12H5m6-6-6 6 6 6"/></svg>{{.Labels.Back}}</a>
    <div class="post-share-box">
      <p class="post-share-status" role="status" aria-live="polite" data-post-share-status></p>
      <button type="button" class="post-share" hidden data-post-share data-url="{{.ShareURL}}" data-title="{{.Title}}" data-text="{{.Summary}}" data-copied="{{.Labels.Copied}}" data-failed="{{.Labels.ShareFailed}}"><svg viewBox="0 0 24 24" aria-hidden="true"><path d="M12 15V3m-4 4 4-4 4 4M7 11H5v10h14V11h-2"/></svg>{{.Labels.Share}}</button>
    </div>
  </div>
  <article class="forum-post post">
    <header class="post-head{{if .Cover}} has-cover{{end}}">
      <div class="post-intro">
        <p class="post-category"><a href="{{.CategoryHref}}">{{.Category}}</a></p>
        <h1{{with .Language}} lang="{{.}}"{{end}}>{{.Title}}</h1>{{if .Summary}}
        <p class="post-summary"{{with .Language}} lang="{{.}}"{{end}}>{{.Summary}}</p>{{end}}
        <div class="post-byline">
          {{if .Team}}<span class="post-avatar" aria-hidden="true"><span class="brand-logo"></span></span>{{end}}
          <p><span class="visually-hidden">{{.Labels.By}} </span>{{if .AboutHref}}<a class="post-author" href="{{.AboutHref}}">{{.Author}}</a>{{else}}<span class="post-author">{{.Author}}</span>{{end}}<span class="post-dot" aria-hidden="true">·</span><span class="visually-hidden">{{.Labels.Published}} </span><time datetime="{{.PublishedISO}}">{{.PublishedDay}}</time>{{if .UpdatedISO}}
            <span class="post-updated">{{.Labels.Updated}} <time datetime="{{.UpdatedISO}}">{{.UpdatedDay}}</time></span>{{end}}</p>
        </div>
      </div>{{with .Cover}}
      <figure class="post-cover"><img src="{{.Src}}" srcset="{{.Srcset}}" sizes="(min-width: 64rem) 36rem, 100vw" alt="{{.Alt}}" width="{{.Width}}" height="{{.Height}}" decoding="async" fetchpriority="high"></figure>{{end}}
    </header>
    <div class="post-columns{{if .Side}} has-side{{end}}">
      <div class="post-content">{{if .ShowOriginal}}
        <p class="post-original">{{.Labels.Original}}</p>{{end}}
        <div class="post-body"{{with .Language}} lang="{{.}}"{{end}}{{if .ShowOriginal}} data-forum-original{{end}}>{{range .Blocks}}{{if eq .Kind "heading"}}
          <h2>{{.Text}}</h2>{{else if eq .Kind "bullets"}}
          <ul>{{range .Items}}<li>{{.}}</li>{{end}}</ul>{{else}}
          <p>{{range $i, $line := .Lines}}{{if $i}}<br>{{end}}{{$line}}{{end}}</p>{{end}}{{end}}
        </div>{{with .Action}}
        <p class="post-action"><a href="{{.Href}}">{{.Label}}{{if .Note}} <small>({{.Note}})</small>{{end}}</a></p>{{end}}{{if .Related}}
        <nav class="post-related" aria-labelledby="post-related">
          <h2 id="post-related">{{.Labels.Related}}</h2>
          <ul>{{range .Related}}<li><a href="{{.Href}}">{{.Label}}{{if .Note}} <small>({{.Note}})</small>{{end}}</a></li>{{end}}</ul>
        </nav>{{end}}
        <p class="post-source">{{.Source}} {{if .UpdatedISO}}{{.Labels.Updated}} {{.UpdatedDay}}{{else}}{{.Labels.Published}} {{.PublishedDay}}{{end}}.</p>
      </div>{{if .Side}}
      <aside class="post-side" aria-labelledby="post-others">
        <div class="post-side-inner">
          <h2 id="post-others">{{.Labels.Others}}</h2>
          {{template "forumOtherPosts" .Side}}
        </div>
      </aside>{{end}}
    </div>
  </article>{{if .More}}
  <section class="post-more" aria-labelledby="post-more">
    <h2 id="post-more">{{.Labels.More}}</h2>
    {{template "forumOtherPosts" .More}}
  </section>{{end}}
  <div class="post-end">{{if .Categories}}
    <nav class="post-categories" aria-labelledby="post-categories">
      <h2 id="post-categories">{{.Labels.Categories}}</h2>
      <ul>{{range .Categories}}<li><a href="{{.Href}}">{{.Label}}</a> <span>{{.Note}}</span></li>{{end}}</ul>
    </nav>{{end}}
    <nav class="post-links" aria-label="{{.Labels.End}}">{{range .EndLinks}}<a href="{{.Href}}">{{.Label}}</a>{{end}}</nav>{{if .AppHref}}
    <p class="post-app"><a href="{{.AppHref}}">{{.Labels.App}}</a></p>{{end}}
  </div>
{{end}}
`
