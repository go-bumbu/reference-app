// Package client is a Go client for the /api/v0 HTTP API described in
// docs/openapi/api-v0.yaml.
//
// It is written by hand against the spec and depends on the standard library
// only: it shares no types with the server, so the wire format is the one
// contract between them (app/router's client test runs it against the real
// router to keep both honest).
//
// Errors returned by the API are *ProblemError values (RFC 9457); compare them with
// errors.Is against ErrNotFound, ErrUnauthorized, ErrForbidden, ErrValidation,
// ErrConflict and ErrQueueFull, or use errors.As for the details.
//
// A client authenticates as the proxy's signed-in user (WithHeader, in
// development), or with an API key (WithAPIKey).
package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

// apiPrefix is the mount point of the API, the spec's first `servers` entry:
// the signed-in user's, behind the auth proxy.
const apiPrefix = "/api/v0"

// keyMountPrefix is the key-only mount of the same API, the spec's second
// `servers` entry, used with WithAPIKey.
const keyMountPrefix = "/api/key/v0"

// maxResponseBytes caps how much of a response body is read.
const maxResponseBytes = 10 << 20

// Client calls the API. It is safe for concurrent use.
type Client struct {
	base    string // escaped URL of the API mount, without a trailing slash
	prefix  string // the API mount, apiPrefix or keyMountPrefix
	http    *http.Client
	headers http.Header
}

// Option configures a Client.
type Option func(*Client)

// WithHTTPClient sets the http.Client used for requests; the default is a
// client with a 30 seconds timeout.
func WithHTTPClient(hc *http.Client) Option {
	return func(c *Client) { c.http = hc }
}

// WithHeader adds a header to every request, e.g. the identity headers a
// trusted proxy would set when talking to the server directly in development.
func WithHeader(key, value string) Option {
	return func(c *Client) { c.headers.Add(key, value) }
}

// WithAPIKey authenticates every request with an API key, on the API's
// key-only mount (/api/key/v0): the operations the key's scopes open, as the
// key's owner. A key cannot manage keys.
func WithAPIKey(key string) Option {
	return func(c *Client) {
		c.prefix = keyMountPrefix
		c.headers.Set("Authorization", "Bearer "+key)
	}
}

// New returns a Client for the server at baseURL (scheme and host, optionally
// a path prefix the server is mounted under), e.g. "http://localhost:8080".
func New(baseURL string, opts ...Option) (*Client, error) {
	u, err := url.Parse(baseURL)
	if err != nil {
		return nil, fmt.Errorf("client: invalid base URL: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, fmt.Errorf("client: base URL %q must use http or https", baseURL)
	}
	if u.Host == "" {
		return nil, fmt.Errorf("client: base URL %q has no host", baseURL)
	}
	if u.RawQuery != "" || u.Fragment != "" {
		return nil, fmt.Errorf("client: base URL %q must not have a query or fragment", baseURL)
	}
	c := &Client{
		prefix:  apiPrefix,
		http:    &http.Client{Timeout: 30 * time.Second},
		headers: http.Header{},
	}
	for _, opt := range opts {
		opt(c)
	}
	c.base = strings.TrimSuffix(u.String(), "/") + c.prefix
	return c, nil
}

// Info is the server's build information.
type Info struct {
	Version   string `json:"version"`
	BuildTime string `json:"buildTime"`
	Commit    string `json:"commit"`
	GoVersion string `json:"goVersion"`
}

// Me is the authenticated caller.
type Me struct {
	UserID   string `json:"userId"`
	Subject  string `json:"subject"`
	TenantID string `json:"tenantId"`
	Tenant   string `json:"tenant"`
	// APIKey is the key the client authenticates with (WithAPIKey), nil otherwise.
	APIKey *MeAPIKey `json:"apiKey,omitempty"`
}

// MeAPIKey is the API key a request was made with.
type MeAPIKey struct {
	ID     string   `json:"id"`
	Name   string   `json:"name"`
	Scopes []string `json:"scopes"`
}

// Note is a note of the caller's tenant.
type Note struct {
	ID        string    `json:"id"`
	CreatedBy string    `json:"createdBy"`
	Title     string    `json:"title"`
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"createdAt"`
	// TagIDs are the tags the note carries, ascending.
	TagIDs []uint `json:"tagIds"`
}

// NoteInput holds the fields of a new note.
type NoteInput struct {
	Title string `json:"title"`
	Body  string `json:"body,omitempty"`
}

// ListNotesOptions narrows ListNotes; the zero value lists every note.
type ListNotesOptions struct {
	// Tag keeps the notes that carry the tag or a tag below it.
	Tag uint
}

// Tag is a tag of the caller's tenant with its subtree. ParentID is 0 at the root.
type Tag struct {
	ID       uint   `json:"id"`
	ParentID uint   `json:"parentId"`
	Name     string `json:"name"`
	Children []Tag  `json:"children"`
}

// TagInput holds the fields of a new tag: ParentID 0 is the root, and a nil
// AfterID places it first among its siblings.
type TagInput struct {
	Name     string `json:"name"`
	ParentID uint   `json:"parentId,omitempty"`
	AfterID  *uint  `json:"afterId,omitempty"`
}

// TagPatch changes a tag; a nil field is left as it is.
type TagPatch struct {
	Name     *string `json:"name,omitempty"`
	ParentID *uint   `json:"parentId,omitempty"`
	AfterID  *uint   `json:"afterId,omitempty"`
}

// Info returns the server's build information; it needs no authentication.
func (c *Client) Info(ctx context.Context) (Info, error) {
	var out Info
	err := c.do(ctx, http.MethodGet, "/info", nil, http.StatusOK, &out)
	return out, err
}

// Me returns the authenticated caller.
func (c *Client) Me(ctx context.Context) (Me, error) {
	var out Me
	err := c.do(ctx, http.MethodGet, "/me", nil, http.StatusOK, &out)
	return out, err
}

// ListNotes returns the notes of the caller's tenant, newest first, narrowed by opts.
func (c *Client) ListNotes(ctx context.Context, opts ListNotesOptions) ([]Note, error) {
	var out struct {
		Items []Note `json:"items"`
	}
	path := "/notes"
	if opts.Tag != 0 {
		path += "?tagId=" + strconv.FormatUint(uint64(opts.Tag), 10)
	}
	if err := c.do(ctx, http.MethodGet, path, nil, http.StatusOK, &out); err != nil {
		return nil, err
	}
	return out.Items, nil
}

// GetNote returns a note of the caller's tenant; a missing note, or one of
// another tenant, is ErrNotFound.
func (c *Client) GetNote(ctx context.Context, id string) (Note, error) {
	var out Note
	err := c.do(ctx, http.MethodGet, "/notes/"+url.PathEscape(id), nil, http.StatusOK, &out)
	return out, err
}

// CreateNote creates a note in the caller's tenant; input breaking a rule is
// ErrValidation, with the failing fields in ProblemError.Errors.
func (c *Client) CreateNote(ctx context.Context, in NoteInput) (Note, error) {
	var out Note
	err := c.do(ctx, http.MethodPost, "/notes", in, http.StatusCreated, &out)
	return out, err
}

// UpdateNote replaces the title and body of a note of the caller's tenant;
// a missing note is ErrNotFound, input breaking a rule is ErrValidation.
func (c *Client) UpdateNote(ctx context.Context, id string, in NoteInput) (Note, error) {
	var out Note
	err := c.do(ctx, http.MethodPut, "/notes/"+url.PathEscape(id), in, http.StatusOK, &out)
	return out, err
}

// DeleteNote deletes a note of the caller's tenant; a missing note is ErrNotFound.
func (c *Client) DeleteNote(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, "/notes/"+url.PathEscape(id), nil, http.StatusNoContent, nil)
}

// AddNoteTag gives a note the tag and returns the note; a missing note or tag
// is ErrNotFound. A note that carries the tag already is left as it is.
func (c *Client) AddNoteTag(ctx context.Context, noteID string, tagID uint) (Note, error) {
	var out Note
	err := c.do(ctx, http.MethodPut, noteTagPath(noteID, tagID), nil, http.StatusOK, &out)
	return out, err
}

// RemoveNoteTag takes the tag off a note and returns the note; a missing note
// or tag is ErrNotFound.
func (c *Client) RemoveNoteTag(ctx context.Context, noteID string, tagID uint) (Note, error) {
	var out Note
	err := c.do(ctx, http.MethodDelete, noteTagPath(noteID, tagID), nil, http.StatusOK, &out)
	return out, err
}

func noteTagPath(noteID string, tagID uint) string {
	return "/notes/" + url.PathEscape(noteID) + "/tags/" + strconv.FormatUint(uint64(tagID), 10)
}

// Tags returns the tag tree of the caller's tenant: the tags at the root, each
// with its subtree.
func (c *Client) Tags(ctx context.Context) ([]Tag, error) {
	var out struct {
		Items []Tag `json:"items"`
	}
	if err := c.do(ctx, http.MethodGet, "/tags", nil, http.StatusOK, &out); err != nil {
		return nil, err
	}
	return out.Items, nil
}

// CreateTag creates a tag; input breaking a rule is ErrValidation, a name a
// sibling has already is ErrConflict.
func (c *Client) CreateTag(ctx context.Context, in TagInput) (Tag, error) {
	var out Tag
	err := c.do(ctx, http.MethodPost, "/tags", in, http.StatusCreated, &out)
	return out, err
}

// UpdateTag renames, moves and/or reorders a tag and returns it with its
// subtree; a missing tag is ErrNotFound, a patch breaking a rule ErrValidation,
// a name a sibling has already ErrConflict.
func (c *Client) UpdateTag(ctx context.Context, id uint, p TagPatch) (Tag, error) {
	var out Tag
	err := c.do(ctx, http.MethodPatch, tagPath(id), p, http.StatusOK, &out)
	return out, err
}

// DeleteTag deletes a tag and its subtree; a missing tag is ErrNotFound.
func (c *Client) DeleteTag(ctx context.Context, id uint) error {
	return c.do(ctx, http.MethodDelete, tagPath(id), nil, http.StatusNoContent, nil)
}

func tagPath(id uint) string {
	return "/tags/" + strconv.FormatUint(uint64(id), 10)
}

// do sends the request and decodes a wantStatus response into out; any other
// status becomes a *ProblemError. path must already be escaped.
func (c *Client) do(ctx context.Context, method, path string, body any, wantStatus int, out any) error {
	_, err := c.call(ctx, method, path, body, out, wantStatus)
	return err
}

// call is do for an operation with several success statuses: it decodes a
// response of any of them into out and returns which one it was.
func (c *Client) call(ctx context.Context, method, path string, body, out any, want ...int) (int, error) {
	resp, err := c.send(ctx, method, path, body, "application/json, application/problem+json")
	if err != nil {
		return 0, err
	}
	if !slices.Contains(want, resp.status) {
		return 0, newProblemError(resp)
	}
	if out == nil { // a response without a body, e.g. 204
		return resp.status, nil
	}
	if err := json.Unmarshal(resp.body, out); err != nil {
		return 0, fmt.Errorf("client: %s %s: decode response: %w", method, path, err)
	}
	return resp.status, nil
}

// response is what send keeps of an HTTP response: the body is read and
// closed already, so no caller can leak it.
type response struct {
	status      int
	contentType string
	body        []byte
}

// send sends the request and reads and closes the response body.
func (c *Client) send(ctx context.Context, method, path string, body any, accept string) (response, error) {
	var reqBody io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return response{}, fmt.Errorf("client: encode request: %w", err)
		}
		reqBody = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, reqBody)
	if err != nil {
		return response{}, fmt.Errorf("client: build request: %w", err)
	}
	maps.Copy(req.Header, c.headers)
	req.Header.Set("Accept", accept)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return response{}, fmt.Errorf("client: %s %s: %w", method, path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return response{}, fmt.Errorf("client: %s %s: read response: %w", method, path, err)
	}
	return response{status: resp.StatusCode, contentType: resp.Header.Get("Content-Type"), body: data}, nil
}

// Sentinel errors a *ProblemError matches with errors.Is, by status code.
var (
	ErrUnauthorized = errors.New("unauthorized")
	ErrNotFound     = errors.New("not found")
	ErrValidation   = errors.New("validation failed")
	ErrConflict     = errors.New("conflict")
	// ErrForbidden is an API key that may not do what was asked (403).
	ErrForbidden = errors.New("forbidden")
	// ErrQueueFull is a full job queue (429): try again later.
	ErrQueueFull = errors.New("job queue full")
)

// ProblemError is an error response of the API: an RFC 9457 problem details body,
// or, when the response is not one (e.g. a proxy's error page), the status
// with the start of the body as Detail.
type ProblemError struct {
	Type      string       `json:"type"`
	Title     string       `json:"title"`
	Status    int          `json:"status"`
	Detail    string       `json:"detail,omitempty"`
	Instance  string       `json:"instance,omitempty"`
	Reference string       `json:"reference,omitempty"`
	Errors    []FieldError `json:"errors,omitempty"`
}

// FieldError is one failing field of a validation problem.
type FieldError struct {
	// Pointer is a JSON pointer to the field, e.g. "/title".
	Pointer string `json:"pointer"`
	Detail  string `json:"detail"`
}

func (p *ProblemError) Error() string {
	msg := fmt.Sprintf("api error %d", p.Status)
	if p.Title != "" {
		msg += " " + p.Title
	}
	if p.Detail != "" {
		msg += ": " + p.Detail
	}
	return msg
}

// Is maps the status code onto the package's sentinel errors.
func (p *ProblemError) Is(target error) bool {
	switch target {
	case ErrUnauthorized:
		return p.Status == http.StatusUnauthorized
	case ErrNotFound:
		return p.Status == http.StatusNotFound
	case ErrValidation:
		return p.Status == http.StatusUnprocessableEntity
	case ErrConflict:
		return p.Status == http.StatusConflict
	case ErrForbidden:
		return p.Status == http.StatusForbidden
	case ErrQueueFull:
		return p.Status == http.StatusTooManyRequests
	}
	return false
}

// Slug is the stable last path segment of Type, e.g. "not_found".
func (p *ProblemError) Slug() string {
	return p.Type[strings.LastIndex(p.Type, "/")+1:]
}

// maxDetailLen bounds the Detail taken from a body that is not problem+json.
const maxDetailLen = 512

// newProblemError builds the *ProblemError of an error response.
func newProblemError(resp response) *ProblemError {
	p := &ProblemError{}
	if strings.HasPrefix(resp.contentType, "application/problem+json") {
		_ = json.Unmarshal(resp.body, p) // a broken body still yields the status below
	} else {
		p.Detail = strings.TrimSpace(string(resp.body))
		if len(p.Detail) > maxDetailLen {
			p.Detail = strings.ToValidUTF8(p.Detail[:maxDetailLen], "")
		}
	}
	p.Status = resp.status
	if p.Title == "" {
		p.Title = http.StatusText(resp.status)
	}
	return p
}
