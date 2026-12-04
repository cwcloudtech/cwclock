package aidownload

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
)

// S3 keeps the AI downloads in an S3-compatible bucket (AWS, Scaleway, OVH,
// MinIO...) instead of the local disk (CWCLOCK_AI_DOWNLOAD_STORAGE=s3), so that
// every replica of the API serves a link another one created. Only the object
// calls the Store needs, signed with AWS Signature Version 4. It implements
// Remote.
type S3 struct {
	Endpoint  string // https://s3.fr-par.scw.cloud (default: AWS for Region)
	Region    string
	Bucket    string
	AccessKey string
	SecretKey string
	Prefix    string // prepended to every key (e.g. "cwclock/ai-downloads/")
	PathStyle bool   // endpoint/bucket/key instead of bucket.endpoint/key (MinIO)
	Client    *http.Client
}

// Configured: a bucket and credentials are set.
func (c *S3) Configured() bool {
	return c != nil && c.Bucket != "" && c.AccessKey != "" && c.SecretKey != ""
}

func (c *S3) endpoint() string {
	if e := strings.TrimRight(strings.TrimSpace(c.Endpoint), "/"); e != "" {
		if !strings.Contains(e, "://") {
			e = "https://" + e
		}
		return e
	}
	return "https://s3." + c.region() + ".amazonaws.com"
}

func (c *S3) region() string {
	if c.Region != "" {
		return c.Region
	}
	return "us-east-1"
}

// objectURL is the object's address, path-style or virtual-hosted.
func (c *S3) objectURL(key string) (*url.URL, error) {
	u, err := url.Parse(c.endpoint())
	if err != nil {
		return nil, err
	}
	key = c.Prefix + strings.TrimLeft(key, "/")
	if c.PathStyle {
		u.Path = strings.TrimRight(u.Path, "/") + "/" + c.Bucket + "/" + key
	} else {
		u.Host = c.Bucket + "." + u.Host
		u.Path = strings.TrimRight(u.Path, "/") + "/" + key
	}
	return u, nil
}

// Put stores an object.
func (c *S3) Put(ctx context.Context, key, contentType string, data []byte) error {
	resp, err := c.do(ctx, http.MethodPut, key, contentType, data)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return s3Error(resp)
}

// Get reads an object.
func (c *S3) Get(ctx context.Context, key string) ([]byte, error) {
	resp, err := c.do(ctx, http.MethodGet, key, "", nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if err := s3Error(resp); err != nil {
		return nil, err
	}
	return io.ReadAll(resp.Body)
}

// Delete removes an object (a missing one is not an error).
func (c *S3) Delete(ctx context.Context, key string) error {
	resp, err := c.do(ctx, http.MethodDelete, key, "", nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil
	}
	return s3Error(resp)
}

// List lists the objects under prefix (after the client's Prefix), every page.
func (c *S3) List(ctx context.Context, prefix string) ([]RemoteObject, error) {
	if !c.Configured() {
		return nil, fmt.Errorf("S3 storage is not configured")
	}
	out := []RemoteObject{}
	token := ""
	for {
		u, err := c.bucketURL()
		if err != nil {
			return nil, err
		}
		q := url.Values{"list-type": {"2"}, "prefix": {c.Prefix + strings.TrimLeft(prefix, "/")}}
		if token != "" {
			q.Set("continuation-token", token)
		}
		u.RawQuery = canonicalQuery(q)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
		if err != nil {
			return nil, err
		}
		empty := sha256.Sum256(nil)
		req.Header.Set("X-Amz-Content-Sha256", hex.EncodeToString(empty[:]))
		signV4(req, c.AccessKey, c.SecretKey, c.region(), time.Now())
		client := c.Client
		if client == nil {
			client = &http.Client{Timeout: 60 * time.Second}
		}
		resp, err := client.Do(req)
		if err != nil {
			return nil, err
		}
		if err := s3Error(resp); err != nil {
			resp.Body.Close()
			return nil, err
		}
		var page struct {
			Contents []struct {
				Key          string
				LastModified time.Time
				Size         int64
			}
			IsTruncated           bool
			NextContinuationToken string
		}
		err = xml.NewDecoder(resp.Body).Decode(&page)
		resp.Body.Close()
		if err != nil {
			return nil, err
		}
		for _, o := range page.Contents {
			out = append(out, RemoteObject{Key: strings.TrimPrefix(o.Key, c.Prefix), Modified: o.LastModified})
		}
		if !page.IsTruncated || page.NextContinuationToken == "" {
			return out, nil
		}
		token = page.NextContinuationToken
	}
}

// bucketURL is the bucket's address, path-style or virtual-hosted.
func (c *S3) bucketURL() (*url.URL, error) {
	u, err := url.Parse(c.endpoint())
	if err != nil {
		return nil, err
	}
	if c.PathStyle {
		u.Path = strings.TrimRight(u.Path, "/") + "/" + c.Bucket
	} else {
		u.Host = c.Bucket + "." + u.Host
		u.Path = "/"
	}
	return u, nil
}

func s3Error(resp *http.Response) error {
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return nil
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
	code := ""
	if i := bytes.Index(body, []byte("<Code>")); i >= 0 {
		rest := body[i+6:]
		if j := bytes.Index(rest, []byte("</Code>")); j >= 0 {
			code = " " + string(rest[:j])
		}
	}
	return fmt.Errorf("S3 answered %d%s", resp.StatusCode, code)
}

func (c *S3) do(ctx context.Context, method, key, contentType string, body []byte) (*http.Response, error) {
	if !c.Configured() {
		return nil, fmt.Errorf("S3 storage is not configured (CWCLOCK_AI_DOWNLOAD_S3_BUCKET, CWCLOCK_AI_DOWNLOAD_S3_ACCESS_KEY, CWCLOCK_AI_DOWNLOAD_S3_SECRET_KEY)")
	}
	u, err := c.objectURL(key)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, method, u.String(), bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.ContentLength = int64(len(body))
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	sum := sha256.Sum256(body)
	req.Header.Set("X-Amz-Content-Sha256", hex.EncodeToString(sum[:]))
	signV4(req, c.AccessKey, c.SecretKey, c.region(), time.Now())
	client := c.Client
	if client == nil {
		client = &http.Client{Timeout: 60 * time.Second}
	}
	return client.Do(req)
}

// signV4 signs a request for S3 (the payload's sha256 must already be in
// X-Amz-Content-Sha256): the host, the content type, the range and every
// x-amz-* header are signed.
func signV4(req *http.Request, accessKey, secretKey, region string, now time.Time) {
	amzDate := now.UTC().Format("20060102T150405Z")
	day := amzDate[:8]
	req.Header.Set("X-Amz-Date", amzDate)

	headers := map[string]string{"host": req.URL.Host}
	for name, values := range req.Header {
		l := strings.ToLower(name)
		if strings.HasPrefix(l, "x-amz-") || l == "content-type" || l == "range" {
			headers[l] = strings.TrimSpace(strings.Join(values, ","))
		}
	}
	names := make([]string, 0, len(headers))
	for n := range headers {
		names = append(names, n)
	}
	sort.Strings(names)
	var canonHeaders strings.Builder
	for _, n := range names {
		canonHeaders.WriteString(n + ":" + headers[n] + "\n")
	}
	signed := strings.Join(names, ";")

	canonical := strings.Join([]string{
		req.Method,
		s3EscapePath(req.URL.Path),
		canonicalQuery(req.URL.Query()),
		canonHeaders.String(),
		signed,
		req.Header.Get("X-Amz-Content-Sha256"),
	}, "\n")
	scope := day + "/" + region + "/s3/aws4_request"
	sum := sha256.Sum256([]byte(canonical))
	toSign := "AWS4-HMAC-SHA256\n" + amzDate + "\n" + scope + "\n" + hex.EncodeToString(sum[:])

	k := hmacSHA256([]byte("AWS4"+secretKey), day)
	k = hmacSHA256(k, region)
	k = hmacSHA256(k, "s3")
	k = hmacSHA256(k, "aws4_request")
	sig := hex.EncodeToString(hmacSHA256(k, toSign))
	req.Header.Set("Authorization", "AWS4-HMAC-SHA256 Credential="+accessKey+"/"+scope+", SignedHeaders="+signed+", Signature="+sig)
}

func hmacSHA256(key []byte, data string) []byte {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(data))
	return m.Sum(nil)
}

// s3EscapePath URI-encodes each segment of a path (RFC 3986, '/' kept).
func s3EscapePath(p string) string {
	if p == "" {
		return "/"
	}
	segs := strings.Split(p, "/")
	for i, s := range segs {
		segs[i] = s3Escape(s)
	}
	return strings.Join(segs, "/")
}

func s3Escape(s string) string {
	var b strings.Builder
	for _, c := range []byte(s) {
		if (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-' || c == '_' || c == '.' || c == '~' {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

func canonicalQuery(q url.Values) string {
	if len(q) == 0 {
		return ""
	}
	keys := make([]string, 0, len(q))
	for k := range q {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var parts []string
	for _, k := range keys {
		vals := append([]string(nil), q[k]...)
		sort.Strings(vals)
		for _, v := range vals {
			parts = append(parts, s3Escape(k)+"="+s3Escape(v))
		}
	}
	return strings.Join(parts, "&")
}

var _ Remote = (*S3)(nil)
