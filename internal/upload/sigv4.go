// Package upload sends the published feed to an S3 compatible bucket (feed
// hosting design, section 5.12). This file holds the request signer.
package upload

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
)

// Credentials are the R2 access key ID and secret access key.
type Credentials struct{ AccessKeyID, SecretAccessKey string }

const algorithm = "AWS4-HMAC-SHA256"

// authorization returns the canonical request, the string to sign and the
// Authorization value for one request, with AWS Signature Version 4. It
// signs the host and every header in h, which must already hold x-amz-date.
// It is pure, so the test suite vectors check it with their own service
// name ("service") and headers.
func authorization(method string, u *url.URL, h http.Header, payloadSHA256 string, c Credentials, region, service string, at time.Time) (creq, sts, authz string) {
	at = at.UTC()

	// The host is signed from the URL, because Go sends the Host header from
	// there and never keeps it in the header map.
	values := map[string]string{"host": strings.TrimSpace(u.Host)}
	for name, vs := range h {
		lower := strings.ToLower(name)
		// An Authorization from an earlier sign of the same map is not part of
		// the request that is signed; signing it would make a retry fail.
		if lower == "host" || lower == "authorization" {
			continue
		}
		folded := make([]string, len(vs))
		for i, v := range vs {
			// AWS asks to trim a value and to fold each run of inner spaces.
			folded[i] = strings.Join(strings.Fields(v), " ")
		}
		// Two keys can differ only in case when a caller sets the map directly;
		// the canonical form has one line for the name, so the values join.
		joined := strings.Join(folded, ",")
		if old, ok := values[lower]; ok {
			joined = old + "," + joined
		}
		values[lower] = joined
	}
	names := make([]string, 0, len(values))
	for name := range values {
		names = append(names, name)
	}
	sort.Strings(names)
	var canonicalHeaders strings.Builder
	for _, name := range names {
		canonicalHeaders.WriteString(name + ":" + values[name] + "\n")
	}
	signedHeaders := strings.Join(names, ";")

	creq = strings.Join([]string{
		method,
		canonicalPath(u.Path),
		canonicalQuery(u.RawQuery),
		canonicalHeaders.String(),
		signedHeaders,
		payloadSHA256,
	}, "\n")

	scope := at.Format("20060102") + "/" + region + "/" + service + "/aws4_request"
	creqHash := sha256.Sum256([]byte(creq))
	sts = strings.Join([]string{algorithm, at.Format("20060102T150405Z"), scope, hex.EncodeToString(creqHash[:])}, "\n")

	key := hmacSHA256([]byte("AWS4"+c.SecretAccessKey), at.Format("20060102"))
	key = hmacSHA256(key, region)
	key = hmacSHA256(key, service)
	key = hmacSHA256(key, "aws4_request")
	signature := hex.EncodeToString(hmacSHA256(key, sts))

	authz = algorithm + " Credential=" + c.AccessKeyID + "/" + scope +
		", SignedHeaders=" + signedHeaders + ", Signature=" + signature
	return creq, sts, authz
}

// sign adds x-amz-date, x-amz-content-sha256 and Authorization to h for one
// request to u, for service s3, through authorization. payloadSHA256 is the
// lowercase hex SHA-256 of the body (of no bytes for GET, HEAD and DELETE).
func sign(method string, u *url.URL, h http.Header, payloadSHA256 string, c Credentials, region string, at time.Time) {
	h.Del("Authorization")
	h.Set("X-Amz-Date", at.UTC().Format("20060102T150405Z"))
	h.Set("X-Amz-Content-Sha256", payloadSHA256)
	_, _, authz := authorization(method, u, h, payloadSHA256, c, region, "s3", at)
	h.Set("Authorization", authz)
}

func hmacSHA256(key []byte, data string) []byte {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(data))
	return m.Sum(nil)
}

// canonicalPath encodes each segment of a decoded path with the RFC 3986
// unreserved set and keeps the slashes. S3 does not encode the path twice, so
// this is the only encoding. An empty path is "/".
func canonicalPath(p string) string {
	if p == "" {
		return "/"
	}
	segments := strings.Split(p, "/")
	for i, s := range segments {
		segments[i] = uriEncode(s)
	}
	return strings.Join(segments, "/")
}

// canonicalQuery sorts the parameters by name, then value, and encodes both
// in the AWS form. No call of the upload sends a query, but a signer that
// ignored one would sign a different request than the one sent.
func canonicalQuery(raw string) string {
	if raw == "" {
		return ""
	}
	type pair struct{ k, v string }
	var pairs []pair
	for _, part := range strings.Split(raw, "&") {
		if part == "" {
			continue
		}
		k, v, _ := strings.Cut(part, "=")
		if dk, err := url.QueryUnescape(k); err == nil {
			k = dk
		}
		if dv, err := url.QueryUnescape(v); err == nil {
			v = dv
		}
		pairs = append(pairs, pair{uriEncode(k), uriEncode(v)})
	}
	sort.Slice(pairs, func(i, j int) bool {
		if pairs[i].k != pairs[j].k {
			return pairs[i].k < pairs[j].k
		}
		return pairs[i].v < pairs[j].v
	})
	out := make([]string, len(pairs))
	for i, p := range pairs {
		out[i] = p.k + "=" + p.v
	}
	return strings.Join(out, "&")
}

// uriEncode percent-encodes every byte except the RFC 3986 unreserved set,
// with upper case hex.
func uriEncode(s string) string {
	const hexDigits = "0123456789ABCDEF"
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		ch := s[i]
		switch {
		case ch >= 'A' && ch <= 'Z', ch >= 'a' && ch <= 'z', ch >= '0' && ch <= '9',
			ch == '-', ch == '_', ch == '.', ch == '~':
			b.WriteByte(ch)
		default:
			b.WriteByte('%')
			b.WriteByte(hexDigits[ch>>4])
			b.WriteByte(hexDigits[ch&15])
		}
	}
	return b.String()
}
