package catalog

import (
	"context"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"
)

var (
	ErrHuggingFaceInput    = errors.New("invalid Hugging Face model request")
	ErrHuggingFaceNotFound = errors.New("Hugging Face repository, revision, or file was not found")
)

const (
	maxHubFiles      = 20000
	maxSelectedFiles = 512
)

type HuggingFaceFile struct {
	Path      string `json:"path"`
	SizeBytes int64  `json:"sizeBytes"`
	digest    string
	gitOID    string
}

type HuggingFaceRepository struct {
	Repo         string            `json:"repo"`
	Revision     string            `json:"revision"`
	Files        []HuggingFaceFile `json:"files"`
	SelectedPath string            `json:"selectedPath,omitempty"`
}

type HuggingFaceDownloadRequest struct {
	Repo     string   `json:"repo"`
	Revision string   `json:"revision"`
	Paths    []string `json:"paths"`
	Role     string   `json:"role,omitempty"`
}

var hubRepoPart = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9_.-]{0,95}$`)
var hubCommit = regexp.MustCompile(`^[a-f0-9]{40}$`)

func hubInput(message string) error {
	return fmt.Errorf("%w: %s", ErrHuggingFaceInput, message)
}

func validHubRepo(repo string) bool {
	parts := strings.Split(repo, "/")
	if len(parts) > 2 {
		return false
	}
	for _, part := range parts {
		if !hubRepoPart.MatchString(part) || !validHubPath(part) {
			return false
		}
	}
	return true
}

func validHubPath(name string) bool {
	if name == "." || len(name) > 4096 || !fs.ValidPath(name) || strings.ContainsAny(name, "\\:*?\"<>|") ||
		strings.ContainsFunc(name, unicode.IsControl) {
		return false
	}
	for _, part := range strings.Split(name, "/") {
		if strings.TrimRight(part, ". ") != part || strings.HasPrefix(strings.ToLower(part), ".g0litellama-") {
			return false
		}
		stem, _, _ := strings.Cut(strings.ToUpper(part), ".")
		stem = strings.TrimRight(stem, " ")
		switch stem {
		case "CON", "PRN", "AUX", "NUL", "CONIN$", "CONOUT$":
			return false
		}
		for _, prefix := range []string{"COM", "LPT"} {
			suffix, ok := strings.CutPrefix(stem, prefix)
			if ok && suffix != "" && strings.Contains("123456789¹²³", suffix) && len([]rune(suffix)) == 1 {
				return false
			}
		}
	}
	return true
}

func parseHuggingFaceLink(link string) (repo, revision, file string, err error) {
	parsed, err := url.Parse(strings.TrimSpace(link))
	if err != nil || len(link) > 8192 || parsed.Scheme != "https" || !strings.EqualFold(parsed.Hostname(), "huggingface.co") ||
		parsed.User != nil || (parsed.Port() != "" && parsed.Port() != "443") {
		return "", "", "", hubInput("enter a model link from https://huggingface.co")
	}
	encoded := strings.Split(strings.Trim(parsed.EscapedPath(), "/"), "/")
	parts := make([]string, len(encoded))
	for i, part := range encoded {
		parts[i], err = url.PathUnescape(part)
		if err != nil {
			return "", "", "", hubInput("the model link has an invalid path")
		}
	}
	marker := len(parts)
	for _, i := range []int{2, 1} {
		if len(parts) > i+1 && (parts[i] == "blob" || parts[i] == "resolve" || parts[i] == "tree") {
			marker = i
			break
		}
	}
	repo = strings.Join(parts[:marker], "/")
	if !validHubRepo(repo) || marker > 2 {
		return "", "", "", hubInput("the link must identify a model repository")
	}
	if marker == len(parts) {
		return repo, revision, "", nil
	}
	revision = parts[marker+1]
	if !validHubPath(revision) {
		return "", "", "", hubInput("the model link has an invalid revision")
	}
	if parts[marker] == "tree" {
		if marker+2 != len(parts) {
			return "", "", "", hubInput("enter a repository, revision, or file link")
		}
		return repo, revision, "", nil
	}
	file = strings.Join(parts[marker+2:], "/")
	if !validHubPath(file) {
		return "", "", "", hubInput("the link must identify a valid model file")
	}
	return repo, revision, file, nil
}

func (c *Catalog) ResolveHuggingFace(ctx context.Context, link string) (HuggingFaceRepository, error) {
	repo, revision, file, err := parseHuggingFaceLink(link)
	if err != nil {
		return HuggingFaceRepository{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	var info struct {
		ID  string `json:"id"`
		SHA string `json:"sha"`
	}
	endpoint := c.baseURL + "/api/models/" + repo
	if revision != "" {
		endpoint += "/revision/" + url.PathEscape(revision)
	}
	if _, err := c.readHubJSON(ctx, endpoint, &info); err != nil {
		return HuggingFaceRepository{}, err
	}
	if !validHubRepo(info.ID) || !hubCommit.MatchString(info.SHA) {
		return HuggingFaceRepository{}, errors.New("Hugging Face returned invalid repository metadata")
	}
	files, err := c.hubFiles(ctx, info.ID, info.SHA)
	if err != nil {
		return HuggingFaceRepository{}, err
	}
	if file != "" {
		present := false
		for _, item := range files {
			if item.Path == file {
				present = true
				break
			}
		}
		if !present {
			return HuggingFaceRepository{}, ErrHuggingFaceNotFound
		}
	}
	return HuggingFaceRepository{Repo: info.ID, Revision: info.SHA, Files: files, SelectedPath: file}, nil
}

func (c *Catalog) hubFiles(ctx context.Context, repo, revision string) ([]HuggingFaceFile, error) {
	endpoint := c.baseURL + "/api/models/" + repo + "/tree/" + revision + "?recursive=true&expand=false"
	initial, err := url.Parse(endpoint)
	if err != nil {
		return nil, errors.New("Hugging Face is not configured")
	}
	files := make([]HuggingFaceFile, 0)
	for page := 0; endpoint != ""; page++ {
		if page >= 64 {
			return nil, errors.New("Hugging Face repository has too many files")
		}
		var entries []struct {
			Type string `json:"type"`
			Path string `json:"path"`
			Size int64  `json:"size"`
			OID  string `json:"oid"`
			LFS  *struct {
				OID string `json:"oid"`
			} `json:"lfs"`
		}
		link, err := c.readHubJSON(ctx, endpoint, &entries)
		if err != nil {
			return nil, err
		}
		for _, entry := range entries {
			if entry.Type != "file" || !validHubPath(entry.Path) || entry.Size < 0 {
				continue
			}
			file := HuggingFaceFile{Path: entry.Path, SizeBytes: entry.Size}
			if entry.LFS != nil {
				digest, err := hex.DecodeString(entry.LFS.OID)
				if err != nil || len(digest) != sha256.Size {
					return nil, errors.New("Hugging Face returned an invalid file checksum")
				}
				file.digest = strings.ToLower(entry.LFS.OID)
			} else if oid := strings.ToLower(entry.OID); hubCommit.MatchString(oid) {
				file.gitOID = oid
			}
			files = append(files, file)
			if len(files) > maxHubFiles {
				return nil, errors.New("Hugging Face repository has too many files")
			}
		}
		endpoint, err = nextHubPage(initial, link)
		if err != nil {
			return nil, err
		}
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	return files, nil
}

func nextHubPage(initial *url.URL, link string) (string, error) {
	for _, entry := range strings.Split(link, ",") {
		entry = strings.TrimSpace(entry)
		from, parameters, ok := strings.Cut(entry, ">")
		if !ok || !strings.Contains(parameters, `rel="next"`) {
			continue
		}
		next, err := initial.Parse(strings.TrimPrefix(from, "<"))
		if err != nil || next.User != nil || next.Scheme != initial.Scheme || next.Host != initial.Host || next.Path != initial.Path {
			return "", errors.New("Hugging Face returned invalid pagination")
		}
		return next.String(), nil
	}
	return "", nil
}

func (c *Catalog) readHubJSON(ctx context.Context, endpoint string, target any) (string, error) {
	response, err := c.getHub(ctx, endpoint, false)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	const maxMetadata = 8 << 20
	body, err := io.ReadAll(io.LimitReader(response.Body, maxMetadata+1))
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if err != nil || len(body) > maxMetadata || json.Unmarshal(body, target) != nil {
		return "", errors.New("Hugging Face returned invalid model metadata")
	}
	return strings.Join(response.Header.Values("Link"), ","), nil
}

func (c *Catalog) getHub(ctx context.Context, endpoint string, download bool) (*http.Response, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, errors.New("invalid Hugging Face request")
	}
	if token := huggingFaceToken(); token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	client := *c.client
	client.CheckRedirect = func(next *http.Request, via []*http.Request) error {
		if len(via) >= 5 || next.URL.User != nil {
			return http.ErrUseLastResponse
		}
		if next.URL.Host == request.URL.Host && next.URL.Scheme == request.URL.Scheme {
			return nil
		}
		next.Header.Del("Authorization")
		host := strings.ToLower(next.URL.Host)
		if download && next.URL.Scheme == "https" && (strings.HasSuffix(host, ".hf.co") || host == "cdn-lfs.huggingface.co") {
			return nil
		}
		return http.ErrUseLastResponse
	}
	response, err := client.Do(request)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errors.New("could not connect to Hugging Face")
	}
	if response.StatusCode == http.StatusOK {
		return response, nil
	}
	response.Body.Close()
	switch response.StatusCode {
	case http.StatusNotFound:
		return nil, ErrHuggingFaceNotFound
	case http.StatusUnauthorized, http.StatusForbidden:
		return nil, errors.New("Hugging Face denied access. Check repository permissions and the core's HF_TOKEN environment variable")
	default:
		return nil, fmt.Errorf("Hugging Face returned HTTP %d", response.StatusCode)
	}
}

// Destination identifies a download group for task locking and file placement.
func (request HuggingFaceDownloadRequest) Destination() (string, error) {
	if !validHubRepo(request.Repo) || !hubCommit.MatchString(request.Revision) {
		return "", hubInput("a repository and resolved commit SHA are required")
	}
	role := request.Role
	switch role {
	case "":
		role = "main"
	case "main", "embedding", "reranking", "decision":
	default:
		return "", hubInput("choose a valid runner role")
	}
	if len(request.Paths) == 0 || len(request.Paths) > maxSelectedFiles {
		return "", hubInput("select between 1 and 512 repository files")
	}
	seen := make(map[string]bool, len(request.Paths))
	for _, file := range request.Paths {
		key := strings.ToLower(file)
		if !validHubPath(file) || seen[key] {
			return "", hubInput("select unique, portable repository file paths")
		}
		seen[key] = true
	}
	for file := range seen {
		for dir := path.Dir(file); dir != "."; dir = path.Dir(dir) {
			if seen[dir] {
				return "", hubInput("the selected repository paths conflict")
			}
		}
	}
	repo := request.Repo
	if !strings.Contains(repo, "/") {
		repo = "_legacy/" + repo
	}
	return path.Join("huggingface", repo, role, request.Revision), nil
}

func (c *Catalog) DownloadHuggingFace(ctx context.Context, request HuggingFaceDownloadRequest, progress func(file string, completed, total int64)) error {
	destination, err := request.Destination()
	if err != nil {
		return err
	}
	metadataCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	files, err := c.hubFiles(metadataCtx, request.Repo, request.Revision)
	cancel()
	if err != nil {
		return err
	}
	byPath := make(map[string]HuggingFaceFile, len(files))
	for _, file := range files {
		byPath[file.Path] = file
	}
	var total int64
	for _, name := range request.Paths {
		file, ok := byPath[name]
		if !ok {
			return ErrHuggingFaceNotFound
		}
		if file.SizeBytes >= (1<<63-1)-total {
			return errors.New("Hugging Face model download is too large")
		}
		total += file.SizeBytes
	}
	if err := os.MkdirAll(c.modelRoot, 0o700); err != nil {
		return errors.New("could not create the models folder")
	}
	root, err := os.OpenRoot(c.modelRoot)
	if err != nil {
		return errors.New("could not open the models folder")
	}
	defer root.Close()
	stage := ".g0litellama-hf-partial-" + rand.Text()
	if err := root.Mkdir(stage, 0o700); err != nil {
		return errors.New("could not create a temporary model folder")
	}
	defer root.RemoveAll(stage)
	verified := make(map[string]fs.FileInfo)
	selected := make([]string, 0, len(request.Paths))
	var completed int64
	for _, name := range request.Paths {
		target := path.Join(destination, name)
		existing, err := verifyExistingHubFile(ctx, root, filepath.FromSlash(target), byPath[name])
		if err != nil {
			return err
		}
		if existing == nil {
			selected = append(selected, name)
		} else {
			verified[filepath.FromSlash(target)] = existing
			completed += byPath[name].SizeBytes
		}
	}
	for _, name := range selected {
		file := byPath[name]
		initial := completed
		if err := c.stageHubFile(ctx, root, stage, request, file, func(written int64) {
			if progress != nil {
				progress(file.Path, initial+written, total)
			}
		}); err != nil {
			return err
		}
		completed += file.SizeBytes
	}
	return c.publishHubFiles(ctx, root, stage, destination, selected, verified)
}

// Verify existing bytes so an interrupted multi-file download can resume
// without replacing a file that someone copied into the models folder.
func verifyExistingHubFile(ctx context.Context, root *os.Root, target string, expected HuggingFaceFile) (fs.FileInfo, error) {
	info, err := root.Lstat(target)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, errors.New("a selected model destination is inaccessible")
	}
	digest, hexDigest := expected.checksum()
	conflict := errors.New("a selected model file already exists with different or unverified contents")
	if hexDigest == "" || !info.Mode().IsRegular() || info.Size() != expected.SizeBytes {
		return nil, conflict
	}
	file, err := root.Open(target)
	if err != nil {
		return nil, conflict
	}
	defer file.Close()
	current, err := file.Stat()
	if err != nil || !sameModelFile(info, current) {
		return nil, conflict
	}
	body := hubFileReader{ctx: ctx, reader: file}
	written, err := io.Copy(digest, io.LimitReader(body, expected.SizeBytes+1))
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil || written != expected.SizeBytes || hex.EncodeToString(digest.Sum(nil)) != hexDigest {
		return nil, conflict
	}
	return info, nil
}

type hubFileReader struct {
	ctx    context.Context
	reader io.Reader
}

func (r hubFileReader) Read(buffer []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.reader.Read(buffer)
}

func (file HuggingFaceFile) checksum() (hash.Hash, string) {
	if file.digest != "" {
		return sha256.New(), file.digest
	}
	// A Git blob ID includes the object header before the file contents.
	digest := sha1.New()
	fmt.Fprintf(digest, "blob %d\x00", file.SizeBytes)
	return digest, file.gitOID
}

func (c *Catalog) stageHubFile(ctx context.Context, root *os.Root, stage string, request HuggingFaceDownloadRequest, file HuggingFaceFile, progress func(int64)) error {
	parts := strings.Split(file.Path, "/")
	for i := range parts {
		parts[i] = url.PathEscape(parts[i])
	}
	endpoint := c.baseURL + "/" + request.Repo + "/resolve/" + request.Revision + "/" + strings.Join(parts, "/")
	response, err := c.getHub(ctx, endpoint, true)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	staged := filepath.FromSlash(path.Join(stage, file.Path))
	if err := root.MkdirAll(filepath.Dir(staged), 0o700); err != nil {
		return errors.New("could not create a temporary model subfolder")
	}
	output, err := root.OpenFile(staged, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return errors.New("could not open a temporary model file")
	}
	digest, hexDigest := file.checksum()
	nextReport := time.Now().Add(250 * time.Millisecond)
	progress(0)
	body := &downloadProgressReader{reader: io.LimitReader(response.Body, file.SizeBytes+1), report: func(written int64) {
		if now := time.Now(); !now.Before(nextReport) && written <= file.SizeBytes {
			progress(written)
			nextReport = now.Add(250 * time.Millisecond)
		}
	}}
	written, copyErr := io.Copy(io.MultiWriter(output, digest), body)
	closeErr := output.Close()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if copyErr != nil || closeErr != nil {
		return errors.New("could not write the model file")
	}
	if written != file.SizeBytes {
		return errors.New("downloaded file size differs from Hugging Face metadata")
	}
	if hexDigest != "" && hex.EncodeToString(digest.Sum(nil)) != hexDigest {
		return errors.New("downloaded file checksum differs from Hugging Face metadata")
	}
	progress(written)
	return nil
}

func (c *Catalog) publishHubFiles(ctx context.Context, root *os.Root, stage, destination string, files []string, verified map[string]fs.FileInfo) error {
	c.refreshMu.Lock()
	defer c.refreshMu.Unlock()
	for target, previous := range verified {
		current, err := root.Lstat(target)
		if err != nil || !sameModelFile(previous, current) {
			return errors.New("a selected model file changed during the download")
		}
	}
	published := make(map[string]fs.FileInfo, len(files))
	commit := false
	defer func() {
		if !commit {
			for target, created := range published {
				current, err := root.Lstat(target)
				if err == nil && sameModelFile(created, current) {
					_ = root.Remove(target)
				}
			}
		}
	}()
	for _, name := range files {
		if err := ctx.Err(); err != nil {
			return err
		}
		staged := filepath.FromSlash(path.Join(stage, name))
		target := filepath.FromSlash(path.Join(destination, name))
		if err := root.MkdirAll(filepath.Dir(target), 0o700); err != nil {
			return errors.New("could not create the model destination folder")
		}
		info, err := root.Lstat(staged)
		if err != nil {
			return errors.New("could not read the staged model file")
		}
		err = moveModelFile(root, staged, target)
		if errors.Is(err, os.ErrExist) {
			return errors.New("a selected model file already exists")
		}
		if err != nil {
			return errors.New("could not publish the model file")
		}
		published[target] = info
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	commit = true
	return nil
}
