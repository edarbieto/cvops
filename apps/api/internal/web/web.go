// Package web serves the single-page app embedded in the binary (ADR-010).
package web

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"fmt"
	"html"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"time"
)

//go:embed all:dist
var files embed.FS

// Options are the instance settings the pages depend on.
type Options struct {
	PublicURL     string // scheme://host[/path], no trailing slash
	AllowIndexing bool   // search engines may index the public pages
}

// page is what link previews and search engines read from a public page's HTML: they do
// not run the app's JavaScript.
type page struct{ title, description string }

// Public pages, in English: the app translates them once it runs.
var pages = map[string]page{
	"/": {"CVOps: your CV, versioned",
		"Write your CV once as plain text, keep every version you send, translate it, and know which one went to which job. Free software you can run yourself."},
	"/about":   {"About CVOps", "Versions, source code, license and third-party notices of this CVOps instance."},
	"/privacy": {"Privacy policy · CVOps", "What this CVOps instance stores about you, why, and how to download or delete it."},
	"/terms":   {"Terms of use · CVOps", "The rules for using this CVOps instance."},
}

// shared is the preview of a share link (/s/…): the CV itself stays out of search engines.
var shared = page{"Shared CV · CVOps", "A CV shared from CVOps."}

// Handler serves the built web app: its files, and index.html for every other path so the
// app's own router takes over. Vite's hashed files under /assets/ never change and are
// cached for a year; everything else is revalidated. Public pages carry their title,
// description and link-preview tags; every other page asks search engines to stay away.
// Without a build (development) it answers 404.
func Handler(opts Options) http.Handler {
	dist, _ := fs.Sub(files, "dist")
	index, err := fs.ReadFile(dist, "index.html")
	if err != nil {
		return http.NotFoundHandler()
	}
	return handler(dist, index, opts)
}

func handler(dist fs.FS, index []byte, opts Options) http.Handler {
	rendered := map[string][]byte{}
	for p, meta := range pages {
		rendered[p] = render(index, opts, p, meta, opts.AllowIndexing)
	}
	app := render(index, opts, "", page{"CVOps", ""}, false)
	share := render(index, opts, "", shared, false)
	robots := robotsTxt(opts)
	sitemap := sitemapXML(opts)

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		clean := path.Clean("/" + r.URL.Path)
		name := strings.TrimPrefix(clean, "/")

		switch clean {
		case "/robots.txt":
			serve(w, r, "robots.txt", "text/plain; charset=utf-8", "no-cache", robots)
			return
		case "/sitemap.xml":
			if !opts.AllowIndexing {
				http.NotFound(w, r)
				return
			}
			serve(w, r, "sitemap.xml", "application/xml; charset=utf-8", "no-cache", sitemap)
			return
		}

		// The app moved under /app: old addresses (bookmarks, the installed app) follow it.
		if clean == "/account" || clean == "/applications" || strings.HasPrefix(clean, "/cvs/") {
			target := "/app" + clean
			if r.URL.RawQuery != "" {
				target += "?" + r.URL.RawQuery
			}
			http.Redirect(w, r, target, http.StatusMovedPermanently)
			return
		}

		if name != "" && name != "index.html" {
			if data, err := fs.ReadFile(dist, name); err == nil {
				cache := "no-cache"
				switch {
				case strings.HasPrefix(name, "assets/"):
					cache = "public, max-age=31536000, immutable" // content-hashed names
				case strings.HasPrefix(name, "themes/"):
					// Pictures of rendercv's themes: they change only with an engine upgrade.
					cache = "public, max-age=86400"
				}
				serve(w, r, name, "", cache, data)
				return
			}
			// A missing hashed file is an old build's: 404, not the app's HTML.
			if strings.HasPrefix(name, "assets/") || path.Ext(name) != "" {
				http.NotFound(w, r)
				return
			}
		}

		body, public := rendered[clean]
		switch {
		case public:
		case strings.HasPrefix(clean, "/s/"):
			body = share
		default:
			body = app
		}
		if !public || !opts.AllowIndexing {
			w.Header().Set("X-Robots-Tag", "noindex, nofollow")
		}
		serve(w, r, "index.html", "text/html; charset=utf-8", "no-cache", body)
	})
}

func serve(w http.ResponseWriter, r *http.Request, name, contentType, cache string, data []byte) {
	if contentType != "" {
		w.Header().Set("Content-Type", contentType)
	}
	w.Header().Set("Cache-Control", cache)
	// Embedded files have no modification time: the ETag is what lets a browser revalidate
	// a file it already has (304) instead of downloading it again.
	sum := sha256.Sum256(data)
	w.Header().Set("ETag", `"`+hex.EncodeToString(sum[:8])+`"`)
	http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(data))
}

// render puts a page's title and meta tags into index.html. canonical is the page's path,
// empty for pages that are not public.
func render(index []byte, opts Options, canonical string, meta page, indexable bool) []byte {
	esc := html.EscapeString
	var tags strings.Builder
	robots := "noindex, nofollow"
	if indexable {
		robots = "index, follow"
	}
	fmt.Fprintf(&tags, "<meta name=\"robots\" content=\"%s\" />\n", robots)
	if meta.description != "" {
		image := opts.PublicURL + "/og-image.png"
		fmt.Fprintf(&tags, "<meta name=\"description\" content=\"%s\" />\n", esc(meta.description))
		fmt.Fprintf(&tags, "<meta property=\"og:site_name\" content=\"CVOps\" />\n<meta property=\"og:type\" content=\"website\" />\n")
		fmt.Fprintf(&tags, "<meta property=\"og:title\" content=\"%s\" />\n", esc(meta.title))
		fmt.Fprintf(&tags, "<meta property=\"og:description\" content=\"%s\" />\n", esc(meta.description))
		fmt.Fprintf(&tags, "<meta property=\"og:image\" content=\"%s\" />\n", esc(image))
		fmt.Fprintf(&tags, "<meta property=\"og:image:width\" content=\"1200\" />\n<meta property=\"og:image:height\" content=\"630\" />\n")
		fmt.Fprintf(&tags, "<meta property=\"og:image:alt\" content=\"CVOps\" />\n")
		fmt.Fprintf(&tags, "<meta name=\"twitter:card\" content=\"summary_large_image\" />\n")
	}
	if canonical != "" {
		url := opts.PublicURL + canonical
		if canonical == "/" {
			url = opts.PublicURL + "/"
		}
		fmt.Fprintf(&tags, "<link rel=\"canonical\" href=\"%s\" />\n<meta property=\"og:url\" content=\"%s\" />\n", esc(url), esc(url))
	}
	out := bytes.Replace(index, []byte("<title>CVOps</title>"), []byte("<title>"+esc(meta.title)+"</title>"), 1)
	return bytes.Replace(out, []byte("</head>"), []byte(tags.String()+"</head>"), 1)
}

func robotsTxt(opts Options) []byte {
	if !opts.AllowIndexing {
		return []byte("User-agent: *\nDisallow: /\n")
	}
	return []byte("User-agent: *\nAllow: /$\nAllow: /about$\nAllow: /privacy$\nAllow: /terms$\nAllow: /og-image.png\nDisallow: /\n\nSitemap: " + opts.PublicURL + "/sitemap.xml\n")
}

func sitemapXML(opts Options) []byte {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n" + `<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">` + "\n")
	for _, p := range []string{"/", "/about", "/privacy", "/terms"} {
		fmt.Fprintf(&b, "  <url><loc>%s</loc></url>\n", html.EscapeString(opts.PublicURL+p))
	}
	b.WriteString("</urlset>\n")
	return []byte(b.String())
}
