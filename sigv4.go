package aetherupload

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/url"
	"sort"
	"strings"
)

const sigV4Algorithm = "AWS4-HMAC-SHA256"

// awsEncode implements SigV4 URI encoding: unreserved chars stay, everything
// else is %XX uppercase. encodeSlash=false keeps '/' intact (path style).
func awsEncode(s string, encodeSlash bool) string {
	const hexDigits = "0123456789ABCDEF"
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') ||
			c == '-' || c == '_' || c == '.' || c == '~' || (c == '/' && !encodeSlash) {
			b.WriteByte(c)
			continue
		}
		b.WriteByte('%')
		b.WriteByte(hexDigits[c>>4])
		b.WriteByte(hexDigits[c&0x0f])
	}
	return b.String()
}

func normalizedHeaders(headers map[string]string) ([]string, map[string]string) {
	values := make(map[string]string, len(headers))
	for name, value := range headers {
		values[strings.ToLower(name)] = strings.Join(strings.Fields(value), " ")
	}
	names := make([]string, 0, len(values))
	for name := range values {
		names = append(names, name)
	}
	sort.Strings(names)
	return names, values
}

func canonicalURI(uri string) string {
	segments := strings.Split(uri, "/")
	for i, seg := range segments {
		segments[i] = awsEncode(seg, true)
	}
	return strings.Join(segments, "/")
}

type queryPair struct{ name, value string }

func parseQueryPairs(rawQuery string) []queryPair {
	if rawQuery == "" {
		return nil
	}
	var pairs []queryPair
	for _, item := range strings.Split(rawQuery, "&") {
		if item == "" {
			continue
		}
		name, value := item, ""
		if eq := strings.IndexByte(item, '='); eq >= 0 {
			name, value = item[:eq], item[eq+1:]
		}
		if dec, err := url.PathUnescape(name); err == nil {
			name = dec
		}
		if dec, err := url.PathUnescape(value); err == nil {
			value = dec
		}
		pairs = append(pairs, queryPair{awsEncode(name, true), awsEncode(value, true)})
	}
	return pairs
}

func sortQueryPairs(pairs []queryPair) {
	sort.Slice(pairs, func(i, j int) bool {
		if pairs[i].name != pairs[j].name {
			return pairs[i].name < pairs[j].name
		}
		return pairs[i].value < pairs[j].value
	})
}

func canonicalQuery(rawQuery string) string {
	pairs := parseQueryPairs(rawQuery)
	sortQueryPairs(pairs)
	parts := make([]string, len(pairs))
	for i, p := range pairs {
		parts[i] = p.name + "=" + p.value
	}
	return strings.Join(parts, "&")
}

func canonicalRequest(method, uri, query string, headers map[string]string, payloadHash string) string {
	names, values := normalizedHeaders(headers)
	var b strings.Builder
	b.WriteString(strings.ToUpper(method))
	b.WriteByte('\n')
	b.WriteString(canonicalURI(uri))
	b.WriteByte('\n')
	b.WriteString(canonicalQuery(query))
	b.WriteByte('\n')
	for _, name := range names {
		b.WriteString(name)
		b.WriteByte(':')
		b.WriteString(values[name])
		b.WriteByte('\n')
	}
	b.WriteByte('\n')
	b.WriteString(strings.Join(names, ";"))
	b.WriteByte('\n')
	b.WriteString(payloadHash)
	return b.String()
}

func sigScope(date, region, service string) string {
	return date + "/" + region + "/" + service + "/aws4_request"
}

func stringToSign(amzDate, date, region, service, creq string) string {
	return sigV4Algorithm + "\n" +
		amzDate + "\n" +
		sigScope(date, region, service) + "\n" +
		sha256Hex([]byte(creq))
}

func hmacSHA256(key []byte, data string) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(data))
	return mac.Sum(nil)
}

func signingKey(secretKey, date, region, service string) []byte {
	key := hmacSHA256([]byte("AWS4"+secretKey), date)
	key = hmacSHA256(key, region)
	key = hmacSHA256(key, service)
	return hmacSHA256(key, "aws4_request")
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func authorizationHeader(method, uri, query string, headers map[string]string, payloadHash, accessKey, secretKey, region, service, amzDate string) string {
	date := amzDate[:8]
	creq := canonicalRequest(method, uri, query, headers, payloadHash)
	signature := hex.EncodeToString(hmacSHA256(
		signingKey(secretKey, date, region, service),
		stringToSign(amzDate, date, region, service, creq),
	))
	names, _ := normalizedHeaders(headers)
	return sigV4Algorithm +
		" Credential=" + accessKey + "/" + sigScope(date, region, service) +
		", SignedHeaders=" + strings.Join(names, ";") +
		", Signature=" + signature
}

func presignQuery(method, uri, rawQuery string, headers map[string]string, accessKey, secretKey, region, service, amzDate string, expires int) string {
	date := amzDate[:8]
	names, _ := normalizedHeaders(headers)

	pairs := parseQueryPairs(rawQuery)
	pairs = append(pairs,
		queryPair{awsEncode("X-Amz-Algorithm", true), awsEncode(sigV4Algorithm, true)},
		queryPair{awsEncode("X-Amz-Credential", true), awsEncode(accessKey+"/"+sigScope(date, region, service), true)},
		queryPair{awsEncode("X-Amz-Date", true), awsEncode(amzDate, true)},
		queryPair{awsEncode("X-Amz-Expires", true), awsEncode(itoa(expires), true)},
		queryPair{awsEncode("X-Amz-SignedHeaders", true), awsEncode(strings.Join(names, ";"), true)},
	)
	sortQueryPairs(pairs)
	parts := make([]string, len(pairs))
	for i, p := range pairs {
		parts[i] = p.name + "=" + p.value
	}
	cq := strings.Join(parts, "&")

	creq := canonicalRequest(method, uri, cq, headers, "UNSIGNED-PAYLOAD")
	signature := hex.EncodeToString(hmacSHA256(
		signingKey(secretKey, date, region, service),
		stringToSign(amzDate, date, region, service, creq),
	))
	return cq + "&X-Amz-Signature=" + signature
}
