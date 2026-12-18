package main

import (
	"bufio"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

type victoria struct {
	base, token string
	client      *http.Client
}

func newVictoria(endpoint, token string) (*victoria, error) {
	u, err := url.Parse(strings.TrimSpace(endpoint))
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" ||
		u.Scheme != "https" && !(u.Scheme == "http" && (u.Hostname() == "localhost" || net.ParseIP(u.Hostname()).IsLoopback())) {
		return nil, errors.New("Set an HTTPS or local VictoriaLogs URL in Logs settings, or enable managed collection.")
	}
	client := &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return &victoria{strings.TrimRight(u.String(), "/"), token, client}, nil
}

// All filters are literals. A user cannot append a pipe, change the time
// window or drop the project constraint, even through a shared view.
func logsQL(w window) string {
	exact := func(k, v string) string { return k + ":=" + strconv.Quote(v) }
	terms := []string{exact("project", w.project)}
	if len(w.Services) > 0 {
		var matches []string
		for _, s := range w.Services {
			matches = append(matches, exact("service", s))
		}
		terms = append(terms, "("+strings.Join(matches, " OR ")+")")
	}
	for _, s := range w.exclude {
		terms = append(terms, "NOT "+exact("service", s))
	}
	if w.Level != "" {
		terms = append(terms, exact("level", w.Level))
	}
	if w.Container != "" {
		terms = append(terms, exact("container", w.Container))
	}
	if w.Field != "" {
		terms = append(terms, exact(strconv.Quote("fields."+w.Field), w.Value))
	}
	if w.Text != "" {
		terms = append(terms, "_msg:i("+strconv.Quote(w.Text)+")")
	}
	return strings.Join(terms, " AND ")
}

func (v *victoria) read(ctx context.Context, path string, w window, params url.Values) (io.ReadCloser, error) {
	params.Set("start", w.start.Format(time.RFC3339Nano))
	params.Set("end", w.End.Format(time.RFC3339Nano))
	params.Set("query", logsQL(w))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, v.base+"/select/logsql/"+path, strings.NewReader(params.Encode()))
	if err != nil {
		return nil, errors.New("Check the VictoriaLogs address.")
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if v.token != "" {
		req.Header.Set("Authorization", "Bearer "+v.token)
	}
	res, err := v.client.Do(req) // #nosec G704 -- Only the administrator configures the endpoint. Redirects are disabled.
	if err != nil {
		return nil, errors.New("Could not reach VictoriaLogs. Check the collection status and server address.")
	}
	if res.StatusCode != http.StatusOK {
		_ = res.Body.Close()
		return nil, fmt.Errorf("VictoriaLogs returned HTTP %d. Check the connection and search filters.", res.StatusCode)
	}
	return res.Body, nil
}

const (
	maxLines     = 1000
	maxBytes     = 4 << 20
	maxLineBytes = 1 << 20
)

func (v *victoria) search(ctx context.Context, w window) ([]Entry, bool, error) {
	body, err := v.read(ctx, "query", w, url.Values{"limit": {strconv.Itoa(maxLines + 1)}})
	if err != nil {
		return nil, false, err
	}
	defer body.Close()
	scanner := bufio.NewScanner(body)
	scanner.Buffer(nil, maxLineBytes)
	rows := []Entry{}
	size := 0
	for scanner.Scan() {
		size += len(scanner.Bytes())
		if len(rows) >= maxLines || size > maxBytes {
			return rows, true, nil
		}
		var fields map[string]string
		if err := json.Unmarshal(scanner.Bytes(), &fields); err != nil {
			return nil, false, errors.New("VictoriaLogs returned an invalid record.")
		}
		if row, ok := w.victoriaEntry(fields); ok {
			rows = append(rows, row)
		}
	}
	if scanner.Err() != nil {
		return nil, false, errors.New("The log stream ended early or contained an oversized line.")
	}
	return rows, false, nil
}

// An existing store can return unrelated labels. Only expose the public
// fields from the collector schema, and recheck scope before returning them.
func (w window) victoriaEntry(fields map[string]string) (Entry, bool) {
	at, err := time.Parse(time.RFC3339Nano, fields["_time"])
	if err != nil || !w.request().Contains(at) || fields["project"] != w.project || slices.Contains(w.exclude, fields["service"]) {
		return Entry{}, false
	}
	row := Entry{
		Time: at, Service: fields["service"], Container: fields["container"],
		Level: cmp.Or(fields["level"], "info"), Message: fields["_msg"],
		Fields: map[string]string{},
	}
	for key, value := range fields {
		if name, ok := strings.CutPrefix(key, "fields."); ok {
			row.Fields[name] = value
		}
	}
	if stream := fields["stream"]; stream != "" {
		row.Fields["stream"] = stream
	}
	row.Redact()
	return row, true
}

func (v *victoria) volume(ctx context.Context, w window) ([]Bucket, error) {
	body, err := v.read(ctx, "hits", w, url.Values{"step": {w.step.String()}, "field": {"level"}, "fields_limit": {"16"}})
	if err != nil {
		return nil, err
	}
	defer body.Close()
	var result struct {
		Hits []struct {
			Fields     struct{ Level string }
			Timestamps []time.Time
			Values     []int64
		}
	}
	if json.NewDecoder(io.LimitReader(body, 1<<20)).Decode(&result) != nil {
		return nil, errors.New("Invalid log volume response.")
	}
	seconds := int64(w.step / time.Second)
	start := time.Unix(w.start.Unix()/seconds*seconds, 0).UTC()
	buckets := []Bucket{}
	for at := start; at.Before(w.End); at = at.Add(w.step) {
		buckets = append(buckets, Bucket{Time: at})
	}
	for _, series := range result.Hits {
		if len(series.Timestamps) != len(series.Values) {
			return nil, errors.New("Incomplete log counts.")
		}
		for i, at := range series.Timestamps {
			index := int(at.Sub(start) / w.step)
			if at.Before(start) || index >= len(buckets) {
				continue
			}
			n := series.Values[i]
			buckets[index].Count += n
			if series.Fields.Level == "error" || series.Fields.Level == "fatal" {
				buckets[index].Errors += n
			}
		}
	}
	return buckets, nil
}
