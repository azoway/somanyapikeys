package metrics

import (
	"net/http/httptest"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"
)

// ---------------------------------------------------------------------------
// exposition parsing helpers
// ---------------------------------------------------------------------------

type sample struct {
	name   string
	labels map[string]string
	value  string
	line   string
}

type family struct {
	name    string
	typ     string
	help    string
	samples []sample
}

// sampleRE pins the Prometheus text-format grammar for a sample line. Label
// values must be double-quoted with any embedded quote/backslash escaped, so a
// future dynamic label emitted without escaping fails this test.
var sampleRE = regexp.MustCompile(`^([a-zA-Z_:][a-zA-Z0-9_:]*)(\{(?:[a-zA-Z_][a-zA-Z0-9_]*="(?:[^"\\\n]|\\.)*",?)*\})? (-?[0-9]+(?:\.[0-9]+)?(?:[eE][-+]?[0-9]+)?|[+-]?Inf|NaN)$`)

var labelRE = regexp.MustCompile(`([a-zA-Z_][a-zA-Z0-9_]*)="((?:[^"\\\n]|\\.)*)"`)

// parseExposition groups sample lines under the "# TYPE" that declared them and
// fails on any malformed line or sample with no declared family.
func parseExposition(t *testing.T, body string) map[string]*family {
	t.Helper()
	fams := map[string]*family{}
	var order []string
	// declaredFor maps a sample metric name to the family that may own it.
	owner := func(metric string) *family {
		if f, ok := fams[metric]; ok {
			return f
		}
		for _, n := range order {
			f := fams[n]
			if f.typ != "histogram" && f.typ != "summary" {
				continue
			}
			for _, suf := range []string{"_bucket", "_sum", "_count"} {
				if metric == f.name+suf {
					return f
				}
			}
		}
		return nil
	}

	for _, raw := range strings.Split(body, "\n") {
		line := raw
		if strings.TrimSpace(line) == "" {
			continue
		}
		if strings.HasPrefix(line, "#") {
			fields := strings.Fields(line)
			if len(fields) < 3 {
				t.Fatalf("malformed comment line: %q", line)
			}
			switch fields[1] {
			case "TYPE":
				if len(fields) != 4 {
					t.Fatalf("malformed TYPE line: %q", line)
				}
				name, typ := fields[2], fields[3]
				if f, ok := fams[name]; ok {
					if f.typ != "" {
						t.Fatalf("duplicate # TYPE for %q", name)
					}
					f.typ = typ
					break
				}
				fams[name] = &family{name: name, typ: typ}
				order = append(order, name)
			case "HELP":
				name := fields[2]
				f, ok := fams[name]
				if !ok {
					// HELP precedes TYPE in this exposition; stash it.
					f = &family{name: name}
					fams[name] = f
					order = append(order, name)
				}
				f.help = strings.Join(fields[3:], " ")
			default:
				t.Fatalf("unknown comment directive: %q", line)
			}
			continue
		}
		m := sampleRE.FindStringSubmatch(line)
		if m == nil {
			t.Fatalf("sample line does not match Prometheus text format: %q", line)
		}
		s := sample{name: m[1], value: m[3], labels: map[string]string{}, line: line}
		for _, lm := range labelRE.FindAllStringSubmatch(m[2], -1) {
			s.labels[lm[1]] = lm[2]
		}
		f := owner(s.name)
		if f == nil {
			t.Fatalf("sample %q has no declared # TYPE family", s.name)
		}
		f.samples = append(f.samples, s)
	}
	return fams
}

func scrape(t *testing.T, r *Registry) string {
	t.Helper()
	rec := httptest.NewRecorder()
	r.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/metrics", nil))
	if rec.Code != 200 {
		t.Fatalf("GET /metrics = %d, body %q", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/plain") {
		t.Fatalf("Content-Type = %q, want text/plain...", ct)
	}
	return rec.Body.String()
}

func famSum(f *family) int64 {
	var total int64
	for _, s := range f.samples {
		n, _ := strconv.ParseInt(s.value, 10, 64)
		total += n
	}
	return total
}

func labelValue(t *testing.T, f *family, label, want string) int64 {
	t.Helper()
	for _, s := range f.samples {
		if s.labels[label] == want {
			n, err := strconv.ParseInt(s.value, 10, 64)
			if err != nil {
				t.Fatalf("sample %q value not an integer: %v", s.line, err)
			}
			return n
		}
	}
	t.Fatalf("family %s has no sample with %s=%q", f.name, label, want)
	return 0
}

func plain(t *testing.T, f *family) int64 {
	t.Helper()
	if len(f.samples) != 1 {
		t.Fatalf("family %s: got %d samples, want 1", f.name, len(f.samples))
	}
	n, err := strconv.ParseInt(f.samples[0].value, 10, 64)
	if err != nil {
		t.Fatalf("sample %q value not an integer: %v", f.samples[0].line, err)
	}
	return n
}

// ---------------------------------------------------------------------------
// exposition format
// ---------------------------------------------------------------------------

// TestExpositionTypesMatchSamples pins that each declared # TYPE is consistent
// with the samples that follow. A histogram exposed as "summary" (or a summary
// emitting _bucket) is a real scrape-breaking bug that this repo already hit.
func TestExpositionTypesMatchSamples(t *testing.T) {
	r := New()
	r.IncRequest(200)
	r.IncRequest(404)
	r.IncRequest(500)
	r.IncRequest(302)
	r.IncKeySwitch()
	r.IncRateLimited()
	r.ObserveUpstream(true, 42*time.Millisecond)
	r.ObserveUpstream(false, 4*time.Second)
	r.AddTokens(10, 20, 0)

	fams := parseExposition(t, scrape(t, r))
	if len(fams) == 0 {
		t.Fatal("no metric families exposed")
	}

	validTypes := map[string]bool{"counter": true, "gauge": true, "histogram": true, "summary": true, "untyped": true}
	for name, f := range fams {
		if f.typ == "" {
			t.Fatalf("family %s has HELP but no TYPE", name)
		}
		if !validTypes[f.typ] {
			t.Fatalf("family %s: unknown type %q", name, f.typ)
		}
		if f.help == "" {
			t.Fatalf("family %s has no # HELP", name)
		}
		if len(f.samples) == 0 {
			t.Fatalf("family %s declared but has no samples", name)
		}
		switch f.typ {
		case "counter", "gauge":
			for _, s := range f.samples {
				if s.name != name {
					t.Fatalf("%s declared %s but emitted sample %q", name, f.typ, s.name)
				}
				for _, bad := range []string{"le", "quantile"} {
					if _, ok := s.labels[bad]; ok {
						t.Fatalf("%s sample %q has %s label, which belongs to histogram/summary", f.typ, s.line, bad)
					}
				}
			}
			if !strings.HasSuffix(name, "_total") {
				t.Fatalf("counter %s should end in _total", name)
			}
		case "histogram":
			var haveBucket, haveSum, haveCount, haveInf bool
			for _, s := range f.samples {
				switch s.name {
				case name + "_bucket":
					haveBucket = true
					le, ok := s.labels["le"]
					if !ok {
						t.Fatalf("histogram bucket without le label: %q", s.line)
					}
					if le == "+Inf" {
						haveInf = true
					} else if _, err := strconv.ParseFloat(le, 64); err != nil {
						t.Fatalf("histogram bucket le=%q is not numeric: %q", le, s.line)
					}
					if _, bad := s.labels["quantile"]; bad {
						t.Fatalf("histogram sample has quantile label: %q", s.line)
					}
				case name + "_sum":
					haveSum = true
				case name + "_count":
					haveCount = true
				default:
					t.Fatalf("histogram %s emitted unexpected sample name %q", name, s.name)
				}
			}
			if !haveBucket || !haveSum || !haveCount || !haveInf {
				t.Fatalf("histogram %s incomplete: bucket=%v +Inf=%v sum=%v count=%v",
					name, haveBucket, haveInf, haveSum, haveCount)
			}
		case "summary":
			// A summary must never expose _bucket samples.
			for _, s := range f.samples {
				if s.name == name+"_bucket" {
					t.Fatalf("family %s is declared summary but exposes %s — a histogram must be declared histogram", name, s.name)
				}
			}
		}
	}

	// The latency family in particular must be a histogram, not a summary.
	lat := fams["somanyapikeys_upstream_latency_ms"]
	if lat == nil {
		t.Fatal("somanyapikeys_upstream_latency_ms family missing")
	}
	if lat.typ != "histogram" {
		t.Fatalf("upstream latency declared %q, want histogram", lat.typ)
	}
}

func TestExpositionSampleUniqueness(t *testing.T) {
	r := New()
	r.ObserveUpstream(true, time.Millisecond)
	seen := map[string]bool{}
	for _, line := range strings.Split(scrape(t, r), "\n") {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		id := line[:strings.LastIndex(line, " ")]
		if seen[id] {
			t.Fatalf("duplicate series in one scrape: %q", id)
		}
		seen[id] = true
	}
}

// TestExpositionLabelQuoting checks every label value is a correctly quoted,
// escaped string — the grammar guard for any label value added later.
func TestExpositionLabelQuoting(t *testing.T) {
	r := New()
	r.IncRequest(201)
	r.AddTokens(1, 2, 3)
	r.ObserveUpstream(true, 5*time.Millisecond)
	body := scrape(t, r)

	for _, line := range strings.Split(body, "\n") {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		open := strings.Index(line, "{")
		if open < 0 {
			continue
		}
		close := strings.LastIndex(line, "}")
		if close < open {
			t.Fatalf("unbalanced braces: %q", line)
		}
		inner := line[open+1 : close]
		// Every label must be name="value" with escaped inner quotes.
		stripped := labelRE.ReplaceAllString(inner, "")
		if strings.Trim(stripped, ",") != "" {
			t.Fatalf("label set %q has an unquoted or unescaped label value (line %q)", inner, line)
		}
		for _, lm := range labelRE.FindAllStringSubmatch(inner, -1) {
			if strings.ContainsAny(lm[2], "\n") {
				t.Fatalf("label value contains raw newline: %q", line)
			}
		}
	}
}

// ---------------------------------------------------------------------------
// counters
// ---------------------------------------------------------------------------

func TestRequestsTotalByClass(t *testing.T) {
	r := New()
	cases := []struct {
		status int
		class  string
	}{
		{200, "2xx"}, {201, "2xx"}, {299, "2xx"},
		{300, "other"}, {302, "other"}, {399, "other"},
		{400, "4xx"}, {404, "4xx"}, {429, "4xx"}, {499, "4xx"},
		{500, "5xx"}, {502, "5xx"}, {503, "5xx"}, {599, "5xx"}, {600, "5xx"},
		{0, "other"}, {100, "other"}, {199, "other"},
	}
	want := map[string]int64{}
	for _, tc := range cases {
		r.IncRequest(tc.status)
		want[tc.class]++
	}

	fams := parseExposition(t, scrape(t, r))
	f := fams["somanyapikeys_requests_total"]
	if f == nil {
		t.Fatal("somanyapikeys_requests_total missing")
	}
	// All four classes are always exposed (zero included).
	if len(f.samples) != 4 {
		t.Fatalf("got %d class samples, want 4", len(f.samples))
	}
	for _, class := range []string{"2xx", "4xx", "5xx", "other"} {
		if got := labelValue(t, f, "class", class); got != want[class] {
			t.Fatalf("class %s = %d, want %d", class, got, want[class])
		}
	}
	if got, total := famSum(f), int64(len(cases)); got != total {
		t.Fatalf("sum of classes = %d, want %d", got, total)
	}
}

func TestSimpleCountersIncrement(t *testing.T) {
	r := New()
	for i := 0; i < 3; i++ {
		r.IncKeySwitch()
	}
	for i := 0; i < 5; i++ {
		r.IncRateLimited()
	}
	r.ObserveUpstream(true, time.Millisecond)
	r.ObserveUpstream(true, time.Millisecond)
	r.ObserveUpstream(false, time.Millisecond)

	fams := parseExposition(t, scrape(t, r))
	if got := plain(t, fams["somanyapikeys_key_switches_total"]); got != 3 {
		t.Fatalf("key_switches_total = %d, want 3", got)
	}
	if got := plain(t, fams["somanyapikeys_rate_limited_total"]); got != 5 {
		t.Fatalf("rate_limited_total = %d, want 5", got)
	}
	up := fams["somanyapikeys_upstream_requests_total"]
	if got := labelValue(t, up, "result", "ok"); got != 2 {
		t.Fatalf("upstream ok = %d, want 2", got)
	}
	if got := labelValue(t, up, "result", "fail"); got != 1 {
		t.Fatalf("upstream fail = %d, want 1", got)
	}
}

func TestAddTokens(t *testing.T) {
	cases := []struct {
		name                string
		calls               [][3]int64
		wantP, wantC, wantT int64
	}{
		{"explicit total", [][3]int64{{10, 20, 30}}, 10, 20, 30},
		{"derived total", [][3]int64{{10, 20, 0}}, 10, 20, 30},
		{"prompt only derived", [][3]int64{{7, 0, 0}}, 7, 0, 7},
		{"completion only derived", [][3]int64{{0, 9, 0}}, 0, 9, 9},
		{"all zero", [][3]int64{{0, 0, 0}}, 0, 0, 0},
		{"negatives ignored", [][3]int64{{-5, -6, -7}}, 0, 0, 0},
		{"accumulates", [][3]int64{{1, 2, 3}, {4, 5, 0}}, 5, 7, 12},
		{"total only", [][3]int64{{0, 0, 42}}, 0, 0, 42},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := New()
			for _, c := range tc.calls {
				r.AddTokens(c[0], c[1], c[2])
			}
			f := parseExposition(t, scrape(t, r))["somanyapikeys_tokens_total"]
			if f == nil {
				t.Fatal("somanyapikeys_tokens_total missing")
			}
			if got := labelValue(t, f, "type", "prompt"); got != tc.wantP {
				t.Fatalf("prompt = %d, want %d", got, tc.wantP)
			}
			if got := labelValue(t, f, "type", "completion"); got != tc.wantC {
				t.Fatalf("completion = %d, want %d", got, tc.wantC)
			}
			if got := labelValue(t, f, "type", "total"); got != tc.wantT {
				t.Fatalf("total = %d, want %d", got, tc.wantT)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// histogram
// ---------------------------------------------------------------------------

func TestHistogramCumulativeBuckets(t *testing.T) {
	r := New()
	obs := []time.Duration{
		10 * time.Millisecond,
		120 * time.Millisecond,
		3 * time.Second,
		60 * time.Second,
	}
	var wantSum int64
	for _, d := range obs {
		r.ObserveUpstream(true, d)
		wantSum += d.Milliseconds()
	}

	f := parseExposition(t, scrape(t, r))["somanyapikeys_upstream_latency_ms"]
	if f == nil {
		t.Fatal("latency histogram missing")
	}

	type bucket struct {
		le    float64
		count int64
	}
	var buckets []bucket
	var sum, count int64
	seenSum, seenCount := false, false
	for _, s := range f.samples {
		switch s.name {
		case f.name + "_bucket":
			n, err := strconv.ParseInt(s.value, 10, 64)
			if err != nil {
				t.Fatalf("bucket value %q: %v", s.value, err)
			}
			le := s.labels["le"]
			if le == "+Inf" {
				buckets = append(buckets, bucket{le: 1e18, count: n})
				continue
			}
			v, err := strconv.ParseFloat(le, 64)
			if err != nil {
				t.Fatalf("le=%q: %v", le, err)
			}
			buckets = append(buckets, bucket{le: v, count: n})
		case f.name + "_sum":
			sum, _ = strconv.ParseInt(s.value, 10, 64)
			seenSum = true
		case f.name + "_count":
			count, _ = strconv.ParseInt(s.value, 10, 64)
			seenCount = true
		}
	}
	if !seenSum || !seenCount {
		t.Fatalf("missing _sum (%v) or _count (%v)", seenSum, seenCount)
	}
	if count != int64(len(obs)) {
		t.Fatalf("_count = %d, want %d", count, len(obs))
	}
	if sum != wantSum {
		t.Fatalf("_sum = %d, want %d", sum, wantSum)
	}
	if len(buckets) < 2 {
		t.Fatalf("got %d buckets, want at least 2", len(buckets))
	}

	// Buckets are emitted in ascending le order and are cumulative, so counts
	// must be monotonically non-decreasing and end at _count.
	sortedByLe := append([]bucket(nil), buckets...)
	sort.Slice(sortedByLe, func(i, j int) bool { return sortedByLe[i].le < sortedByLe[j].le })
	for i := range buckets {
		if buckets[i].le != sortedByLe[i].le {
			t.Fatalf("buckets not emitted in ascending le order: %v", buckets)
		}
	}
	for i := 1; i < len(buckets); i++ {
		if buckets[i].count < buckets[i-1].count {
			t.Fatalf("bucket counts not cumulative: le=%v count=%d after le=%v count=%d",
				buckets[i].le, buckets[i].count, buckets[i-1].le, buckets[i-1].count)
		}
	}
	if last := buckets[len(buckets)-1]; last.count != count {
		t.Fatalf("+Inf bucket = %d, want _count %d", last.count, count)
	}

	// Every observation <= le must be counted in that bucket.
	for _, b := range buckets[:len(buckets)-1] {
		var want int64
		for _, d := range obs {
			if float64(d.Milliseconds()) <= b.le {
				want++
			}
		}
		if b.count != want {
			t.Fatalf("bucket le=%v = %d, want %d", b.le, b.count, want)
		}
	}
}

func TestHistogramEmptyIsStillWellFormed(t *testing.T) {
	f := parseExposition(t, scrape(t, New()))["somanyapikeys_upstream_latency_ms"]
	if f == nil {
		t.Fatal("latency histogram missing on a fresh registry")
	}
	for _, s := range f.samples {
		if s.value != "0" {
			t.Fatalf("fresh registry sample %q should be 0", s.line)
		}
	}
}

func TestHistogramZeroAndHugeObservations(t *testing.T) {
	r := New()
	r.ObserveUpstream(true, 0)                    // 0ms — lands in the lowest bucket
	r.ObserveUpstream(true, 10*time.Minute)       // beyond the top finite bucket
	r.ObserveUpstream(true, 400*time.Microsecond) // truncates to 0ms

	f := parseExposition(t, scrape(t, r))["somanyapikeys_upstream_latency_ms"]
	var inf, low int64
	for _, s := range f.samples {
		if s.name != f.name+"_bucket" {
			continue
		}
		n, _ := strconv.ParseInt(s.value, 10, 64)
		if s.labels["le"] == "+Inf" {
			inf = n
		}
		if s.labels["le"] == "50" {
			low = n
		}
	}
	if inf != 3 {
		t.Fatalf("+Inf = %d, want 3", inf)
	}
	if low != 2 {
		t.Fatalf("le=50 = %d, want 2 (0ms and sub-ms)", low)
	}
}

// ---------------------------------------------------------------------------
// enable / disable and nil safety
// ---------------------------------------------------------------------------

func TestSetEnabledFalseSuppressesOutput(t *testing.T) {
	r := New()
	if !r.Enabled() {
		t.Fatal("New() should be enabled")
	}
	r.IncRequest(200)
	r.IncKeySwitch()
	r.IncRateLimited()
	r.ObserveUpstream(true, time.Second)
	r.AddTokens(1, 1, 2)
	// Compare series values, not the raw body: requestsTotal is a Go map so the
	// order of its sample lines within the family is not stable.
	before := seriesValues(t, scrape(t, r))

	r.SetEnabled(false)
	if r.Enabled() {
		t.Fatal("Enabled() true after SetEnabled(false)")
	}
	rec := httptest.NewRecorder()
	r.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/metrics", nil))
	if rec.Code != 404 {
		t.Fatalf("disabled /metrics = %d, want 404", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "somanyapikeys_") {
		t.Fatalf("disabled handler leaked metrics: %q", rec.Body.String())
	}

	// Recording while disabled must be a no-op.
	r.IncRequest(200)
	r.IncRequest(500)
	r.IncKeySwitch()
	r.IncRateLimited()
	r.ObserveUpstream(false, 9*time.Second)
	r.AddTokens(100, 100, 200)

	r.SetEnabled(true)
	after := seriesValues(t, scrape(t, r))
	if len(after) != len(before) {
		t.Fatalf("series set changed: %d -> %d", len(before), len(after))
	}
	for id, want := range before {
		if got := after[id]; got != want {
			t.Fatalf("series %s changed while disabled: %q -> %q", id, want, got)
		}
	}
}

// seriesValues maps "name{labels}" -> value for order-independent comparison.
func seriesValues(t *testing.T, body string) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, line := range strings.Split(body, "\n") {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		i := strings.LastIndex(line, " ")
		if i < 0 {
			t.Fatalf("sample line without value: %q", line)
		}
		out[line[:i]] = line[i+1:]
	}
	return out
}

func TestNilRegistryIsSafe(t *testing.T) {
	var r *Registry
	if r.Enabled() {
		t.Fatal("nil Registry should not be enabled")
	}
	// None of these may panic. NOTE: SetEnabled is deliberately absent — see
	// TestNilRegistrySetEnabled below.
	r.IncRequest(200)
	r.IncKeySwitch()
	r.IncRateLimited()
	r.ObserveUpstream(true, time.Second)
	r.AddTokens(1, 2, 3)

	rec := httptest.NewRecorder()
	r.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/metrics", nil))
	if rec.Code != 404 {
		t.Fatalf("nil Registry /metrics = %d, want 404", rec.Code)
	}
}

// TestNilRegistrySetEnabled pins SetEnabled's nil-receiver guard, matching every
// other Registry method, so a caller holding a nil registry cannot panic.
func TestNilRegistrySetEnabled(t *testing.T) {
	var r *Registry
	r.SetEnabled(false)
	if r.Enabled() {
		t.Fatal("nil registry must never report enabled")
	}
}

func TestConcurrentRecordingAndScraping(t *testing.T) {
	r := New()
	const n = 200
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < n; i++ {
			r.IncRequest(200)
			r.IncKeySwitch()
			r.IncRateLimited()
			r.ObserveUpstream(i%2 == 0, time.Duration(i)*time.Millisecond)
			r.AddTokens(1, 1, 0)
		}
	}()
	for i := 0; i < 20; i++ {
		_ = scrape(t, r)
	}
	<-done

	fams := parseExposition(t, scrape(t, r))
	if got := labelValue(t, fams["somanyapikeys_requests_total"], "class", "2xx"); got != n {
		t.Fatalf("2xx = %d, want %d", got, n)
	}
	if got := plain(t, fams["somanyapikeys_key_switches_total"]); got != n {
		t.Fatalf("key_switches_total = %d, want %d", got, n)
	}
	lat := fams["somanyapikeys_upstream_latency_ms"]
	for _, s := range lat.samples {
		if s.name == lat.name+"_count" {
			if got, _ := strconv.ParseInt(s.value, 10, 64); got != n {
				t.Fatalf("latency _count = %d, want %d", got, n)
			}
		}
	}
}
