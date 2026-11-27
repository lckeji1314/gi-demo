package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
)

const pluginUpdateOldFile = "existing-plugin.zip"

func pluginUpdateRequest(t *testing.T, fileName string, content []byte) *http.Request {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	for key, value := range map[string]string{
		"id": "7", "name": "Updated plugin", "description": "Updated description", "updateTime": "2026-10-25 12:30:00",
	} {
		if err := writer.WriteField(key, value); err != nil {
			t.Fatal(err)
		}
	}
	if fileName != "" {
		part, err := writer.CreateFormFile("file", fileName)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := part.Write(content); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(http.MethodPost, "/api/system/plugin/update", &body)
	r.Header.Set("Content-Type", writer.FormDataContentType())
	return r
}

func pluginUpdateSeedFile(t *testing.T) {
	t.Helper()
	t.Chdir(t.TempDir())
	if err := os.MkdirAll(pluginUploadDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pluginUploadDir, pluginUpdateOldFile), []byte("original archive"), 0644); err != nil {
		t.Fatal(err)
	}
}

func pluginUpdateAssertOldArchiveOnly(t *testing.T) {
	t.Helper()
	entries, err := os.ReadDir(pluginUploadDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != pluginUpdateOldFile {
		t.Fatalf("original archive was removed or new archive leaked: %v", entries)
	}
	content, err := os.ReadFile(filepath.Join(pluginUploadDir, pluginUpdateOldFile))
	if err != nil || string(content) != "original archive" {
		t.Fatalf("original archive changed: content=%q err=%v", content, err)
	}
}

func pluginUpdateArchive(t *testing.T) []byte {
	t.Helper()
	var body bytes.Buffer
	writer := zip.NewWriter(&body)
	file, err := writer.Create("plugin.php")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.Write([]byte("<?php echo 'updated';")); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return body.Bytes()
}

func pluginUpdateExpectLock(mock sqlmock.Sqlmock) {
	mock.ExpectBegin()
	mock.ExpectQuery("SELECT file_name FROM lc_study_plugins WHERE id = \\? FOR UPDATE").
		WithArgs(int64(7)).WillReturnRows(sqlmock.NewRows([]string{"file_name"}).AddRow(pluginUpdateOldFile))
}

func TestPluginUpdateMultipartMetadataKeepsArchive(t *testing.T) {
	pluginUpdateSeedFile(t)
	mock := xtTestDB(t)
	pluginUpdateExpectLock(mock)
	mock.ExpectExec("UPDATE lc_study_plugins SET name = \\?, description = \\?, update_time = \\? WHERE id = \\?").
		WithArgs("Updated plugin", "Updated description", "2026-10-25 12:30:00", int64(7)).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	w := httptest.NewRecorder()
	updatePluginHandler(w, pluginUpdateRequest(t, "", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("metadata update failed: status=%d body=%s", w.Code, w.Body.String())
	}
	pluginUpdateAssertOldArchiveOnly(t)
}

func TestPluginUpdateUnchangedJSONStillSucceeds(t *testing.T) {
	pluginUpdateSeedFile(t)
	mock := xtTestDB(t)
	pluginUpdateExpectLock(mock)
	mock.ExpectExec("UPDATE lc_study_plugins SET name = \\?, description = \\?, update_time = \\? WHERE id = \\?").
		WithArgs("Updated plugin", "Updated description", "2026-10-25 12:30:00", int64(7)).
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectCommit()
	r := httptest.NewRequest(http.MethodPost, "/api/system/plugin/update", strings.NewReader(
		`{"id":7,"name":"Updated plugin","description":"Updated description","updateTime":"2026-10-25 12:30:00"}`))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	updatePluginHandler(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("unchanged existing record failed: status=%d body=%s", w.Code, w.Body.String())
	}
	pluginUpdateAssertOldArchiveOnly(t)
}

func TestPluginUpdateArchiveReplacement(t *testing.T) {
	for _, tc := range []struct {
		name       string
		execErr    error
		commitErr  error
		wantStatus int
	}{
		{name: "success retains record ID", wantStatus: http.StatusOK},
		{name: "database failure preserves original", execErr: errors.New("update unavailable"), wantStatus: http.StatusInternalServerError},
		{name: "commit failure preserves original", commitErr: errors.New("commit unavailable"), wantStatus: http.StatusInternalServerError},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pluginUpdateSeedFile(t)
			archive := pluginUpdateArchive(t)
			mock := xtTestDB(t)
			pluginUpdateExpectLock(mock)
			update := mock.ExpectExec("UPDATE lc_study_plugins SET name = \\?, description = \\?, update_time = \\?, original_name = \\?, file_name = \\?, file_path = \\?, file_size = \\? WHERE id = \\?").
				WithArgs("Updated plugin", "Updated description", "2026-10-25 12:30:00", "replacement.zip", sqlmock.AnyArg(), sqlmock.AnyArg(), int64(len(archive)), int64(7))
			if tc.execErr != nil {
				update.WillReturnError(tc.execErr)
				mock.ExpectRollback()
			} else {
				update.WillReturnResult(sqlmock.NewResult(0, 1))
				commit := mock.ExpectCommit()
				if tc.commitErr != nil {
					commit.WillReturnError(tc.commitErr)
				}
			}
			w := httptest.NewRecorder()
			updatePluginHandler(w, pluginUpdateRequest(t, "replacement.zip", archive))
			if w.Code != tc.wantStatus {
				t.Fatalf("replacement status=%d want=%d body=%s", w.Code, tc.wantStatus, w.Body.String())
			}
			if tc.wantStatus != http.StatusOK {
				pluginUpdateAssertOldArchiveOnly(t)
				return
			}
			entries, err := os.ReadDir(pluginUploadDir)
			if err != nil {
				t.Fatal(err)
			}
			if len(entries) != 1 || entries[0].Name() == pluginUpdateOldFile || filepath.Ext(entries[0].Name()) != ".zip" {
				t.Fatalf("replacement did not retain only the new archive: %v", entries)
			}
			stored, err := os.ReadFile(filepath.Join(pluginUploadDir, entries[0].Name()))
			if err != nil || !bytes.Equal(stored, archive) {
				t.Fatalf("replacement archive differs: err=%v", err)
			}
		})
	}
}

func TestPluginUpdateRejectsInvalidArchives(t *testing.T) {
	for _, tc := range []struct {
		name     string
		fileName string
		content  []byte
	}{
		{name: "unsupported extension", fileName: "plugin.php", content: pluginUpdateArchive(t)},
		{name: "invalid archive header", fileName: "plugin.zip", content: []byte("not an archive")},
		{name: "empty archive", fileName: "plugin.zip"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pluginUpdateSeedFile(t)
			_ = xtTestDB(t)
			w := httptest.NewRecorder()
			updatePluginHandler(w, pluginUpdateRequest(t, tc.fileName, tc.content))
			if w.Code != http.StatusBadRequest {
				t.Fatalf("invalid archive accepted: status=%d body=%s", w.Code, w.Body.String())
			}
			pluginUpdateAssertOldArchiveOnly(t)
		})
	}
}

type pluginUpdateZeroReader struct{}

func (pluginUpdateZeroReader) Read(p []byte) (int, error) {
	clear(p)
	return len(p), nil
}

func TestPluginUpdateRejectsOversizedArchive(t *testing.T) {
	pluginUpdateSeedFile(t)
	_ = xtTestDB(t)
	var framing bytes.Buffer
	writer := multipart.NewWriter(&framing)
	for key, value := range map[string]string{
		"id": "7", "name": "Updated plugin", "updateTime": "2026-10-25 12:30:00",
	} {
		if err := writer.WriteField(key, value); err != nil {
			t.Fatal(err)
		}
	}
	file, err := writer.CreateFormFile("file", "oversized.zip")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.Write([]byte("PK\x03\x04")); err != nil {
		t.Fatal(err)
	}
	prefixSize := framing.Len()
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	// Stream a file one byte over the limit without allocating the request body.
	body := io.MultiReader(bytes.NewReader(framing.Bytes()[:prefixSize]),
		io.LimitReader(pluginUpdateZeroReader{}, pluginMaxUploadSize-3),
		bytes.NewReader(framing.Bytes()[prefixSize:]))
	r := httptest.NewRequest(http.MethodPost, "/api/system/plugin/update", body)
	r.Header.Set("Content-Type", writer.FormDataContentType())
	w := httptest.NewRecorder()
	updatePluginHandler(w, r)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("oversized archive accepted: status=%d body=%s", w.Code, w.Body.String())
	}
	pluginUpdateAssertOldArchiveOnly(t)
}

func TestPluginUpdateMissingRecordDoesNotStoreArchive(t *testing.T) {
	pluginUpdateSeedFile(t)
	mock := xtTestDB(t)
	mock.ExpectBegin()
	mock.ExpectQuery("SELECT file_name FROM lc_study_plugins WHERE id = \\? FOR UPDATE").
		WithArgs(int64(7)).WillReturnRows(sqlmock.NewRows([]string{"file_name"}))
	mock.ExpectRollback()
	w := httptest.NewRecorder()
	updatePluginHandler(w, pluginUpdateRequest(t, "replacement.zip", pluginUpdateArchive(t)))
	if w.Code != http.StatusNotFound {
		t.Fatalf("missing record did not return 404: status=%d body=%s", w.Code, w.Body.String())
	}
	pluginUpdateAssertOldArchiveOnly(t)
}

func TestPluginDeleteArchiveOnlyAfterCommit(t *testing.T) {
	for _, tc := range []struct {
		name       string
		deleteErr  error
		commitErr  error
		wantStatus int
	}{
		{name: "committed deletion removes archive", wantStatus: http.StatusOK},
		{name: "delete failure preserves archive", deleteErr: errors.New("delete unavailable"), wantStatus: http.StatusInternalServerError},
		{name: "commit failure preserves archive", commitErr: errors.New("commit unavailable"), wantStatus: http.StatusInternalServerError},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pluginUpdateSeedFile(t)
			mock := xtTestDB(t)
			mock.ExpectBegin()
			mock.ExpectQuery("SELECT id, file_name FROM lc_study_plugins WHERE id IN \\(\\?\\) ORDER BY id FOR UPDATE").
				WithArgs(int64(7)).WillReturnRows(sqlmock.NewRows([]string{"id", "file_name"}).AddRow(7, pluginUpdateOldFile))
			deletion := mock.ExpectExec("DELETE FROM lc_study_plugins WHERE id IN \\(\\?\\)").WithArgs(int64(7))
			if tc.deleteErr != nil {
				deletion.WillReturnError(tc.deleteErr)
				mock.ExpectRollback()
			} else {
				deletion.WillReturnResult(sqlmock.NewResult(0, 1))
				commit := mock.ExpectCommit()
				if tc.commitErr != nil {
					commit.WillReturnError(tc.commitErr)
				}
			}
			r := httptest.NewRequest(http.MethodPost, "/api/system/plugin/delete", strings.NewReader(`{"ids":[7]}`))
			r.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			deletePluginHandler(w, r)
			if w.Code != tc.wantStatus {
				t.Fatalf("deletion status=%d want=%d body=%s", w.Code, tc.wantStatus, w.Body.String())
			}
			if tc.wantStatus != http.StatusOK {
				pluginUpdateAssertOldArchiveOnly(t)
				return
			}
			entries, err := os.ReadDir(pluginUploadDir)
			if err != nil || len(entries) != 0 {
				t.Fatalf("committed deletion left archive behind: entries=%v err=%v", entries, err)
			}
		})
	}
}

func TestPluginDeleteMissingRecordRollsBack(t *testing.T) {
	pluginUpdateSeedFile(t)
	mock := xtTestDB(t)
	mock.ExpectBegin()
	mock.ExpectQuery("SELECT id, file_name FROM lc_study_plugins WHERE id IN \\(\\?\\) ORDER BY id FOR UPDATE").
		WithArgs(int64(7)).WillReturnRows(sqlmock.NewRows([]string{"id", "file_name"}))
	mock.ExpectRollback()
	r := httptest.NewRequest(http.MethodPost, "/api/system/plugin/delete", strings.NewReader(`{"ids":[7]}`))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	deletePluginHandler(w, r)
	if w.Code != http.StatusNotFound {
		t.Fatalf("missing deletion did not return 404: status=%d body=%s", w.Code, w.Body.String())
	}
	pluginUpdateAssertOldArchiveOnly(t)
}

func TestPluginUploadStoresArchiveAndReturnsRecord(t *testing.T) {
	t.Chdir(t.TempDir())
	archive := pluginUpdateArchive(t)
	mock := xtTestDB(t)
	mock.ExpectExec("INSERT INTO lc_study_plugins \\(name, description, update_time, original_name, file_name, file_path, file_size\\) VALUES \\(\\?, \\?, \\?, \\?, \\?, \\?, \\?\\)").
		WithArgs("Updated plugin", "Updated description", "2026-10-25 12:30:00", "plugin.zip", sqlmock.AnyArg(), sqlmock.AnyArg(), int64(len(archive))).
		WillReturnResult(sqlmock.NewResult(9, 1))
	r := pluginUpdateRequest(t, "plugin.zip", archive)
	r.URL.Path = "/api/system/plugin/upload"
	w := httptest.NewRecorder()
	uploadPluginHandler(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("upload failed: status=%d body=%s", w.Code, w.Body.String())
	}
	var response struct {
		Data PluginItem `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	item := response.Data
	if item.ID != 9 || item.Name != "Updated plugin" || item.Description != "Updated description" ||
		item.UpdateTime != "2026-10-25 12:30:00" || item.OriginalName != "plugin.zip" || item.FileSize != int64(len(archive)) ||
		item.FileName == "" || filepath.Base(item.FileName) != item.FileName || item.FilePath != pluginUploadURLBase+"/"+item.FileName {
		t.Fatalf("wrong uploaded record: %s", w.Body.String())
	}
	entries, err := os.ReadDir(pluginUploadDir)
	if err != nil || len(entries) != 1 || entries[0].Name() != item.FileName {
		t.Fatalf("wrong uploaded files: entries=%v err=%v", entries, err)
	}
	stored, err := os.ReadFile(filepath.Join(pluginUploadDir, item.FileName))
	if err != nil || !bytes.Equal(stored, archive) {
		t.Fatalf("uploaded archive differs: err=%v", err)
	}
}
