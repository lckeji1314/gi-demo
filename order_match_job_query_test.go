package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestMatchJobQueryMatchesEquivalentCourseTypography(t *testing.T) {
	for _, tc := range []struct{ input, upstream string }{
		{"药理学(药)", "药理学（药）"},
		{"药理学（药）", "药理学(药)"},
		{" 药理学 （ 药 ） ", "药理学(药)"},
		{"大学英语Ａ１", "大学英语a1"},
		{"管理\u00a0英语1", "管理英语1"},
	} {
		t.Run(tc.input, func(t *testing.T) {
			_ = xtTestDB(t)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_ = json.NewEncoder(w).Encode(map[string]interface{}{"code": 1, "data": []map[string]string{{"id": "fixture-course", "name": tc.upstream}}})
			}))
			defer server.Close()
			product := matchJobTestCaches(t, server.URL, 1000)
			payload := matchJobQueryTestPayload()
			payload.Courses = []matchAccountCourse{{Index: 0, Course: tc.input}}
			outcome := queryMatchJobAccount(context.Background(), product, payload)
			if len(outcome.Items) != 1 {
				t.Fatalf("missing matched course: %+v", outcome)
			}
			item := outcome.Items[0]
			if item.Status != "matched" || item.Similarity != 100 || item.MatchedCourse != tc.upstream || item.InputCourse != tc.input || item.MatchedKcid != "fixture-course" {
				t.Fatalf("formatting differences changed course matching or original names: %+v", item)
			}
		})
	}
}

func TestMatchJobQueryPrefersActualCourseOverSimilarVariants(t *testing.T) {
	_ = xtTestDB(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"code":1,"data":[{"id":"other-major","name":"药理学（护）"},{"id":"other-number","name":"药理学1（药）"},{"id":"correct","name":"药理学（药）"}]}`)
	}))
	defer server.Close()
	product := matchJobTestCaches(t, server.URL, 1000)
	payload := matchJobQueryTestPayload()
	payload.Courses = []matchAccountCourse{{Index: 0, Course: "药理学(药)"}}
	outcome := queryMatchJobAccount(context.Background(), product, payload)
	if len(outcome.Items) != 1 || outcome.Items[0].MatchedKcid != "correct" || outcome.Items[0].Similarity != 100 {
		t.Fatalf("similar variant selected over normalized exact match: %+v", outcome)
	}
}

func matchJobQueryTestPayload() matchAccountPayload {
	return matchAccountPayload{School: "自动识别", Account: "fixture-account", Password: matchJobTestPassword, Courses: []matchAccountCourse{{Index: 3, Course: "管理英语1"}, {Index: 7, Course: "管理学基础"}}}
}

func TestMatchJobQueryUsesOneRequestForAllAccountCourses(t *testing.T) {
	_ = xtTestDB(t)
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if err := r.ParseForm(); err != nil {
			t.Error(err)
		}
		if r.Form.Get("account") != "fixture-account" || r.Form.Get("password") != matchJobTestPassword {
			t.Error("upstream credentials differ from fixture")
		}
		fmt.Fprint(w, `{"code":1,"data":[{"id":101,"name":"管理英语1"},{"id":"course-202","name":"管理学基础"}]}`)
	}))
	defer server.Close()
	product := matchJobTestCaches(t, server.URL, 1000)
	outcome := queryMatchJobAccount(context.Background(), product, matchJobQueryTestPayload())
	if calls.Load() != 1 || outcome.Retryable || outcome.Message != "" || len(outcome.Items) != 2 {
		t.Fatalf("unexpected query outcome: calls=%d outcome=%+v", calls.Load(), outcome)
	}
	for i, want := range []struct {
		index int
		id    string
	}{{3, "101"}, {7, "course-202"}} {
		item := outcome.Items[i]
		if item.Index != want.index || item.MatchedKcid != want.id || item.Status != "matched" || item.Similarity != 100 {
			t.Errorf("course result=%+v", item)
		}
	}
	raw, _ := json.Marshal(outcome)
	matchJobTestAssertNoPassword(t, string(raw))
}

func TestMatchJobQueryClassifiesTransientAndPermanentFailures(t *testing.T) {
	for _, tc := range []struct {
		name      string
		status    int
		response  string
		retryable bool
	}{
		{"rate_limited", 429, `{"msg":"slow down"}`, true},
		{"server_error", 500, `{"msg":"unavailable"}`, true},
		{"gateway_error", 502, `{"msg":"upstream unavailable"}`, true},
		{"forbidden", 403, `{"msg":"forbidden"}`, false},
		{"bad_password", 200, `{"code":0,"msg":"密码错误，请稍后重试"}`, false},
		{"missing_account", 200, `{"code":0,"msg":"账号不存在"}`, false},
		{"business_busy", 200, `{"code":0,"msg":"系统繁忙，请稍后重试"}`, true},
		{"empty_courses", 200, `{"code":1,"data":[]}`, false},
		{"invalid_json", 200, `not-json`, true},
		{"invalid_course_list", 200, `{"code":1,"data":null}`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_ = xtTestDB(t)
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				w.WriteHeader(tc.status)
				fmt.Fprint(w, tc.response)
			}))
			defer server.Close()
			product := matchJobTestCaches(t, server.URL, 1000)
			outcome := queryMatchJobAccount(context.Background(), product, matchJobQueryTestPayload())
			if calls.Load() != 1 || outcome.Retryable != tc.retryable || outcome.Message == "" || len(outcome.Items) != 0 {
				t.Fatalf("calls=%d retryable=%t want=%t outcome=%+v", calls.Load(), outcome.Retryable, tc.retryable, outcome)
			}
		})
	}
}

func TestMatchJobQueryNetworkAndTimeoutRemainRetryable(t *testing.T) {
	for _, failure := range []string{"network", "timeout"} {
		t.Run(failure, func(t *testing.T) {
			_ = xtTestDB(t)
			var calls atomic.Int32
			release := make(chan struct{})
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if failure == "network" {
					conn, _, err := w.(http.Hijacker).Hijack()
					if err != nil {
						t.Error(err)
						return
					}
					_ = conn.Close()
					return
				}
				_ = r.ParseForm()
				select {
				case <-r.Context().Done():
				case <-release:
				}
			}))
			defer server.Close()
			defer close(release)
			product := matchJobTestCaches(t, server.URL, 20)
			outcome := queryMatchJobAccount(context.Background(), product, matchJobQueryTestPayload())
			if calls.Load() != 1 || !outcome.Retryable || outcome.Message == "" {
				t.Fatalf("calls=%d outcome=%+v", calls.Load(), outcome)
			}
		})
	}
}

func TestMatchJobQueryErrorMessagesHidePasswords(t *testing.T) {
	_ = xtTestDB(t)
	var diagnosticLog bytes.Buffer
	previousLogWriter := log.Writer()
	log.SetOutput(&diagnosticLog)
	t.Cleanup(func() { log.SetOutput(previousLogWriter) })
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]interface{}{"code": 0, "msg": "密码错误: " + matchJobTestPassword})
	}))
	defer server.Close()
	product := matchJobTestCaches(t, server.URL, 1000)
	outcome := queryMatchJobAccount(context.Background(), product, matchJobQueryTestPayload())
	if outcome.Retryable || !strings.Contains(outcome.Message, "密码错误") {
		t.Fatalf("unexpected outcome=%+v", outcome)
	}
	raw, _ := json.Marshal(outcome)
	matchJobTestAssertNoPassword(t, string(raw))
	if strings.Contains(diagnosticLog.String(), matchJobTestPassword) {
		t.Error("upstream diagnostic log leaked the fixture password")
	}
}

func TestMatchJobQueryCancelledContextDoesNotContactUpstream(t *testing.T) {
	_ = xtTestDB(t)
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1) }))
	defer server.Close()
	product := matchJobTestCaches(t, server.URL, 1000)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	started := time.Now()
	outcome := queryMatchJobAccount(ctx, product, matchJobQueryTestPayload())
	if calls.Load() != 0 || !outcome.Retryable || time.Since(started) > time.Second {
		t.Fatalf("cancelled query contacted upstream or stalled: calls=%d outcome=%+v", calls.Load(), outcome)
	}
}

func TestMatchJobQuerySkipsOversizedLowSimilarityCourseNames(t *testing.T) {
	_ = xtTestDB(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"code": 1,
			"data": []map[string]string{{"name": strings.Repeat("天", 256), "id": "fixture-course"}},
		})
	}))
	defer server.Close()
	product := matchJobTestCaches(t, server.URL, 1000)
	payload := matchJobQueryTestPayload()
	payload.Courses = payload.Courses[:1]
	outcome := queryMatchJobAccount(context.Background(), product, payload)
	if outcome.Retryable || len(outcome.Items) != 1 {
		t.Fatalf("oversized candidate was not resolved as a permanent row failure: %+v", outcome)
	}
	item := outcome.Items[0]
	if item.Status != "failed" || item.MatchedCourse != "" || item.MatchedKcid != "" || item.Msg == "" || item.Similarity != 0 {
		t.Fatalf("oversized candidate escaped into the stored failed result: %+v", item)
	}
}

func TestMatchJobQueryClearsOversizedCourseIDForLowSimilarityCandidate(t *testing.T) {
	_ = xtTestDB(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"code": 1,
			"data": []map[string]string{{"name": "天文摄影", "id": strings.Repeat("界", 6001)}},
		})
	}))
	defer server.Close()
	product := matchJobTestCaches(t, server.URL, 1000)
	payload := matchJobQueryTestPayload()
	payload.Courses = payload.Courses[:1]
	outcome := queryMatchJobAccount(context.Background(), product, payload)
	if outcome.Retryable || len(outcome.Items) != 1 {
		t.Fatalf("oversized candidate ID was not resolved as a permanent row failure: %+v", outcome)
	}
	item := outcome.Items[0]
	if item.Status != "failed" || item.Similarity >= 70 || item.MatchedCourse != "" || item.MatchedKcid != "" || !strings.Contains(item.Msg, "存储限制") {
		t.Fatalf("low-similarity failure retains an invalid course ID: status=%s similarity=%d name=%q idLength=%d msg=%q", item.Status, item.Similarity, item.MatchedCourse, len(item.MatchedKcid), item.Msg)
	}
}
