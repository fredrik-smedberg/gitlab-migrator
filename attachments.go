package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"github.com/xanzy/go-gitlab"
)

// GitLab writes a file attached to a merge request or a comment as a markdown link to
// /uploads/<secret>/<file>, relative to the project, optionally followed by image
// attributes such as {width=571 height=600}. On GitHub that link points nowhere. With
// -migrate-attachments the file is downloaded from GitLab, uploaded to GitHub as a user
// attachment (the endpoint behind `gh ... --attach`, images and videos only) and the link
// is rewritten to the asset URL. Any other file keeps an absolute link to GitLab.
//
// An upload cannot be undone and gives a new URL every time, so every upload is recorded
// in the -attachments-file and reused on later runs: without that the pull request bodies
// and comments would change, and be edited, on every run.

// maxAttachmentImageBytes and maxAttachmentVideoBytes are the limits gh applies.
const (
	maxAttachmentImageBytes int64 = 10 * 1024 * 1024
	maxAttachmentVideoBytes int64 = 100 * 1024 * 1024
)

// attachmentContentTypes lists the extensions the user attachment endpoint accepts.
var attachmentContentTypes = map[string]string{
	".png":  "image/png",
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".gif":  "image/gif",
	".webp": "image/webp",
	".svg":  "image/svg+xml",
	".mp4":  "video/mp4",
	".mov":  "video/quicktime",
	".webm": "video/webm",
}

var attachmentSizeAttrRegexp = regexp.MustCompile(`\b(width|height)\s*=\s*["']?([0-9]+%?)(?:px)?["']?`)

// attachmentLinkRegexp matches a markdown link or image to a GitLab upload of the project at
// base, relative or absolute, with the optional attribute block that follows it.
// Groups: 1 "!" or "", 2 link text, 3 secret, 4 file name as written, 5 attribute block.
func attachmentLinkRegexp(base string) *regexp.Regexp {
	return regexp.MustCompile(`(!?)\[([^\]\n]*)\]\((?:` + regexp.QuoteMeta(base) + `)?/uploads/([0-9a-fA-F]{32})/([^)\s]+)\)(\{[^}\n]*\})?`)
}

// attachmentResolver returns the GitHub URL for a GitLab upload, or ok false when the file
// stays on GitLab. contentType is that of the uploaded file.
type attachmentResolver func(ctx context.Context, secret, filename string) (assetURL, contentType string, ok bool)

// rewriteAttachmentLinks replaces every link to a GitLab upload of the project at base.
// Links to uploads of other projects are left as they are.
func rewriteAttachmentLinks(ctx context.Context, text, base string, resolve attachmentResolver) string {
	if !strings.Contains(text, "/uploads/") {
		return text
	}
	re := attachmentLinkRegexp(base)
	return re.ReplaceAllStringFunc(text, func(match string) string {
		m := re.FindStringSubmatch(match)
		bang, label, secret, filename, attrs := m[1], m[2], m[3], m[4], m[5]

		assetURL, contentType, ok := resolve(ctx, secret, filename)
		if !ok {
			return fmt.Sprintf("%s[%s](%s/uploads/%s/%s)", bang, label, base, secret, filename)
		}

		switch {
		case strings.HasPrefix(contentType, "video/"):
			// GitHub plays a video whose asset URL stands on its own line.
			return "\n" + assetURL + "\n"
		case bang == "":
			return fmt.Sprintf("[%s](%s)", label, assetURL)
		}

		var size strings.Builder
		for _, a := range attachmentSizeAttrRegexp.FindAllStringSubmatch(attrs, -1) {
			fmt.Fprintf(&size, ` %s="%s"`, a[1], a[2])
		}
		if size.Len() == 0 {
			return fmt.Sprintf("![%s](%s)", label, assetURL)
		}
		return fmt.Sprintf(`<img src="%s" alt="%s"%s>`, html.EscapeString(assetURL), html.EscapeString(label), size.String())
	})
}

// attachmentStore remembers the uploaded assets, keyed by GitHub repository and GitLab
// upload, and saves them to a JSON file after every upload.
type attachmentStore struct {
	mu   sync.Mutex
	path string
	urls map[string]string
}

var attachments *attachmentStore

func loadAttachmentStore(path string) (*attachmentStore, error) {
	s := &attachmentStore{path: path, urls: make(map[string]string)}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return s, nil
	}
	if err := json.Unmarshal(data, &s.urls); err != nil {
		return nil, fmt.Errorf("reading %s: %v", path, err)
	}
	return s, nil
}

func attachmentKey(githubRepo, secret, filename string) string {
	return githubRepo + " " + strings.ToLower(secret) + "/" + filename
}

func (s *attachmentStore) get(key string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	u, ok := s.urls[key]
	return u, ok
}

func (s *attachmentStore) put(key, assetURL string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.urls[key] = assetURL
	data, err := json.MarshalIndent(s.urls, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

// rewriteAttachments rewrites the GitLab upload links in a merge request description or
// comment. Without -migrate-attachments the links only become absolute GitLab links.
func (p *project) rewriteAttachments(ctx context.Context, text string) string {
	base := fmt.Sprintf("%s://%s/%s", gitlabScheme, gitlabDomain, p.project.PathWithNamespace)
	return rewriteAttachmentLinks(ctx, text, base, p.resolveAttachment)
}

func (p *project) resolveAttachment(ctx context.Context, secret, filename string) (string, string, bool) {
	if attachments == nil {
		return "", "", false
	}

	name, err := url.PathUnescape(filename)
	if err != nil {
		name = filename
	}
	name = path.Base(name)
	contentType, supported := attachmentContentTypes[strings.ToLower(filepath.Ext(name))]
	if !supported {
		logger.Debug("keeping a GitLab link to an attachment GitHub cannot host", "project", p.project.PathWithNamespace, "file", name)
		return "", "", false
	}

	githubRepo := p.githubPath[0] + "/" + p.githubPath[1]
	key := attachmentKey(githubRepo, secret, filename)
	if assetURL, ok := attachments.get(key); ok {
		return assetURL, contentType, true
	}

	data, _, err := gl.ProjectMarkdownUploads.DownloadProjectMarkdownUploadBySecretAndFilename(p.project.ID, secret, name, gitlab.WithContext(ctx))
	if err != nil {
		logger.Warn("could not download attachment from GitLab, keeping a GitLab link", "project", p.project.PathWithNamespace, "secret", secret, "file", name, "error", err)
		return "", "", false
	}

	limit := maxAttachmentImageBytes
	if strings.HasPrefix(contentType, "video/") {
		limit = maxAttachmentVideoBytes
	}
	if int64(len(data)) > limit || len(data) == 0 {
		logger.Warn("attachment size not accepted by GitHub, keeping a GitLab link", "project", p.project.PathWithNamespace, "secret", secret, "file", name, "bytes", len(data))
		return "", "", false
	}

	assetURL, err := p.uploadAttachment(ctx, name, contentType, data)
	if err != nil {
		logger.Warn("could not upload attachment to GitHub, keeping a GitLab link", "repo", githubRepo, "secret", secret, "file", name, "error", err)
		return "", "", false
	}
	if err := attachments.put(key, assetURL); err != nil {
		// The upload has happened; losing the record means a new upload on the next run.
		sendErr(fmt.Errorf("recording uploaded attachment %s in %s: %v", assetURL, attachments.path, err))
	}
	logger.Info("uploaded attachment", "repo", githubRepo, "file", name, "url", assetURL)
	return assetURL, contentType, true
}

// uploadAttachment sends a file to the user attachment endpoint that `gh --attach` uses
// and returns the asset URL. It needs write access to the repository.
func (p *project) uploadAttachment(ctx context.Context, name, contentType string, data []byte) (string, error) {
	if p.githubRepoID == 0 {
		repo, _, err := gh.Repositories.Get(ctx, p.githubPath[0], p.githubPath[1])
		if err != nil {
			return "", fmt.Errorf("reading repository id: %v", err)
		}
		p.githubRepoID = repo.GetID()
	}

	q := url.Values{}
	q.Set("name", name)
	q.Set("content_type", contentType)
	q.Set("repository_id", strconv.FormatInt(p.githubRepoID, 10))
	endpoint := fmt.Sprintf("https://uploads.%s/user-attachments/assets?%s", githubDomain, q.Encode())

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(data))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("Accept", "application/vnd.github+json")

	resp, err := gh.Client().Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return "", fmt.Errorf("status %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	var asset struct {
		URL string `json:"url"`
	}
	if err := json.Unmarshal(body, &asset); err != nil {
		return "", fmt.Errorf("reading response: %v", err)
	}
	if asset.URL == "" {
		return "", errors.New("the response has no asset URL")
	}
	return asset.URL, nil
}
