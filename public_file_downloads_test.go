package main

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/png"
	"mime"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/go-chi/chi/v5"
)

func publicDownloadTestRouter() http.Handler {
	app := &App{Router: chi.NewRouter(), AuthService: &AuthService{}}
	app.Router.Handle("/uploads/*", uploadsFileServer())
	app.setupRoutes()
	return app.Router
}

func writePublicDownloadFixture(t *testing.T, name string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, data, 0600); err != nil {
		t.Fatal(err)
	}
}

func TestPublicPluginDownloadsAnonymous(t *testing.T) {
	t.Chdir(t.TempDir())
	mock := xtTestDB(t)
	content := []byte("plugin archive contents")
	name := "1792382400000000000_123456789abcdef0123456789abcdef0.zip"
	writePublicDownloadFixture(t, filepath.Join(pluginUploadDir, name), content)
	router := publicDownloadTestRouter()
	for _, path := range []string{
		"/api/extras/plugins/download/" + name,
		"/api/system/plugin/download/" + name,
		"/uploads/plugins/" + name,
	} {
		t.Run(path, func(t *testing.T) {
			if strings.HasPrefix(path, "/api/") {
				mock.ExpectQuery("SELECT id, name, original_name, file_name, file_size,").
					WithArgs(name).WillReturnRows(sqlmock.NewRows([]string{
					"id", "name", "original_name", "file_name", "file_size", "updated_at",
				}).AddRow(7, "Example", "example.zip", name, len(content), "2026-10-19 12:00:00"))
			}
			w := httptest.NewRecorder()
			router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
			if w.Code != http.StatusOK || !bytes.Equal(w.Body.Bytes(), content) {
				t.Fatalf("anonymous download failed: status=%d body=%q", w.Code, w.Body.String())
			}
			if !strings.Contains(w.Header().Get("Cache-Control"), "public") {
				t.Fatalf("download is not publicly cacheable: %v", w.Header())
			}
		})
	}
}

func TestPluginDownloadsDoNotExposeFilesByNumericIDOrDirectory(t *testing.T) {
	t.Chdir(t.TempDir())
	writePublicDownloadFixture(t, filepath.Join(pluginUploadDir, "1792382400000000000_123456789abcdef0123456789abcdef0.zip"), []byte("archive"))
	router := publicDownloadTestRouter()
	for _, path := range []string{
		"/api/extras/plugins/download/7",
		"/api/system/plugin/download/7",
		"/api/extras/plugins/download/7?id=7",
		"/uploads/plugins/",
		"/uploads/plugins",
		"/uploads/plugins./",
		"/uploads/plugins%20/",
		"/uploads/plugins./1792382400000000000_123456789abcdef0123456789abcdef0.zip",
	} {
		t.Run(path, func(t *testing.T) {
			w := httptest.NewRecorder()
			router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
			if w.Code != http.StatusNotFound {
				t.Fatalf("unlisted plugin was exposed: status=%d body=%q", w.Code, w.Body.String())
			}
		})
	}
}

func TestPublicChatImagesAnonymous(t *testing.T) {
	t.Chdir(t.TempDir())
	img := image.NewRGBA(image.Rect(0, 0, 256, 128))
	for y := 0; y < 128; y++ {
		for x := 0; x < 256; x++ {
			img.SetRGBA(x, y, color.RGBA{uint8(x * y), uint8(x + y), uint8(x ^ y), 255})
		}
	}
	var content bytes.Buffer
	if err := png.Encode(&content, img); err != nil {
		t.Fatal(err)
	}
	name := "chat_2_example.png"
	writePublicDownloadFixture(t, filepath.Join(chatImageUploadDir, name), content.Bytes())
	handler := uploadsFileServer()
	for _, query := range []string{"", "?thumb=64"} {
		t.Run(query, func(t *testing.T) {
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/uploads/chat/"+name+query, nil))
			if w.Code != http.StatusOK || !strings.Contains(w.Header().Get("Cache-Control"), "public") {
				t.Fatalf("anonymous image failed: status=%d headers=%v", w.Code, w.Header())
			}
			if query == "" {
				if !bytes.Equal(w.Body.Bytes(), content.Bytes()) {
					t.Fatal("original image contents changed")
				}
			} else {
				config, _, err := image.DecodeConfig(bytes.NewReader(w.Body.Bytes()))
				if err != nil || config.Width > 64 || config.Height > 64 {
					t.Fatalf("invalid thumbnail: config=%v err=%v", config, err)
				}
			}
		})
	}
}

func TestPublicChatAttachmentsAnonymous(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("CHAT_ACCEL_PREFIX", "")
	mock := xtTestDB(t)
	handler := uploadsFileServer()
	for _, ext := range []string{".zip", ".docx", ".mp3", ".mp4", ".png", ".html"} {
		t.Run(ext, func(t *testing.T) {
			name := "file_2_example" + ext
			content := []byte("attachment contents " + ext)
			writePublicDownloadFixture(t, filepath.Join(chatFileUploadDir, name), content)
			expected := mock.ExpectQuery("SELECT display_name FROM lc_study_message_files").
				WithArgs(name, chatAttachmentKindFile)
			downloadName := "original" + ext
			if ext == ".html" {
				// Metadata lookup failures must not prevent public file access.
				expected.WillReturnError(errors.New("metadata unavailable"))
				downloadName = name
			} else {
				expected.WillReturnRows(sqlmock.NewRows([]string{"display_name"}).AddRow(downloadName))
			}
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/uploads/chatfile/"+name, nil))
			if w.Code != http.StatusOK || !bytes.Equal(w.Body.Bytes(), content) {
				t.Fatalf("anonymous attachment failed: status=%d body=%q", w.Code, w.Body.String())
			}
			disposition, params, err := mime.ParseMediaType(w.Header().Get("Content-Disposition"))
			if err != nil || disposition != "attachment" || params["filename"] != downloadName {
				t.Fatalf("download filename lost: %q err=%v", w.Header().Get("Content-Disposition"), err)
			}
			if w.Header().Get("Content-Type") != "application/octet-stream" ||
				!strings.Contains(w.Header().Get("Cache-Control"), "public") ||
				!strings.Contains(w.Header().Get("Content-Security-Policy"), "sandbox") {
				t.Fatalf("attachment response headers changed: %v", w.Header())
			}
		})
	}
}

func TestOtherFileRoutesStillRequireAuthentication(t *testing.T) {
	router := publicDownloadTestRouter()
	for _, path := range []string{
		"/api/youyou/paper/download/example",
		"/api/youyou/dedup/download/example",
		"/api/youyou/polish/download/example",
		"/api/youyou/taskbook/download/example",
		"/api/youyou/proposal/download/example",
		"/api/youyou/format/download/example",
		"/api/youyou/literature/download/example",
		"/api/youyou/internship/log/download/example",
		"/api/youyou/internship/weekly/download/example",
		"/api/youyou/internship/report/download/example",
		"/api/youyou/ppt/download/example",
		"/api/youyou/gradproject/download/example",
		"/api/youyou/gradproject/paper/example",
		"/api/youyou/gradproject/case?category=computer&page=0",
		"/api/youyou/gradproject/case/page?category=computer&page=0",
		"/api/chat/uploadImage",
		"/api/chat/uploadFile",
		"/api/system/plugin/upload",
		"/api/extras/plugins/list",
		"/api/system/plugin/getList",
	} {
		t.Run(path, func(t *testing.T) {
			method := http.MethodGet
			if strings.Contains(path, "/ppt/download/") || strings.Contains(path, "/upload") {
				method = http.MethodPost
			}
			w := httptest.NewRecorder()
			router.ServeHTTP(w, httptest.NewRequest(method, path, nil))
			if w.Code != http.StatusUnauthorized {
				t.Fatalf("protected route no longer requires login: status=%d body=%q", w.Code, w.Body.String())
			}
		})
	}
}
