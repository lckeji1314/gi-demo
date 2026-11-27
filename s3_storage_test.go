package main

import (
	"errors"
	"testing"

	"github.com/aws/smithy-go"
)

func TestSanitizeS3Prefix(t *testing.T) {
	cases := map[string]string{
		"":         "uploads",
		"   ":      "uploads",
		"/":        "uploads",
		"media":    "media",
		"/media/":  "media",
		"a//b":     "a/b",
		"../etc":   "etc",
		"./x/../y": "x/y",
		"a/./b":    "a/b",
	}
	for in, want := range cases {
		if got := sanitizeS3Prefix(in); got != want {
			t.Errorf("sanitizeS3Prefix(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestValidS3BucketName(t *testing.T) {
	valid := []string{"my-bucket", "abc", "a.b.c", "bucket123", "my-very-long-bucket-name-0001"}
	invalid := []string{"", "ab", "-bucket", "bucket-", "MyBucket", "bucket_name", "a..b", "bucket name", "bucket!"}
	for _, name := range valid {
		if !validS3BucketName(name) {
			t.Errorf("validS3BucketName(%q) = false, want true", name)
		}
	}
	for _, name := range invalid {
		if validS3BucketName(name) {
			t.Errorf("validS3BucketName(%q) = true, want false", name)
		}
	}
}

func TestSplitS3Endpoint(t *testing.T) {
	scheme, host := splitS3Endpoint("", "us-west-2")
	if scheme != "https" || host != "s3.us-west-2.amazonaws.com" {
		t.Errorf("default endpoint = %q %q", scheme, host)
	}
	scheme, host = splitS3Endpoint("http://minio.local:9000/", "auto")
	if scheme != "http" || host != "minio.local:9000" {
		t.Errorf("custom endpoint = %q %q", scheme, host)
	}
	scheme, host = splitS3Endpoint("s3.example.com", "auto")
	if scheme != "https" || host != "s3.example.com" {
		t.Errorf("scheme-less endpoint = %q %q", scheme, host)
	}
}

func TestEscapeS3Key(t *testing.T) {
	if got := escapeS3Key("uploads/chat/a b.jpg"); got != "uploads/chat/a%20b.jpg" {
		t.Errorf("escapeS3Key = %q", got)
	}
	if got := escapeS3Key("plain/key.png"); got != "plain/key.png" {
		t.Errorf("escapeS3Key = %q", got)
	}
}

func TestS3ObjectURL(t *testing.T) {
	cfg := s3StorageConfig{Enabled: true, Bucket: "bkt", Region: "us-east-1", Prefix: "uploads"}
	if got := cfg.objectURL("uploads/chat/a.jpg"); got != "https://bkt.s3.us-east-1.amazonaws.com/uploads/chat/a.jpg" {
		t.Errorf("virtual-host URL = %q", got)
	}

	cfg.PathStyle = true
	if got := cfg.objectURL("uploads/chat/a.jpg"); got != "https://s3.us-east-1.amazonaws.com/bkt/uploads/chat/a.jpg" {
		t.Errorf("path-style URL = %q", got)
	}

	cfg.Endpoint = "https://minio.local:9000"
	if got := cfg.objectURL("uploads/chat/a.jpg"); got != "https://minio.local:9000/bkt/uploads/chat/a.jpg" {
		t.Errorf("custom endpoint URL = %q", got)
	}

	cfg.PublicBase = "https://cdn.example.com/static"
	if got := cfg.objectURL("uploads/chat/a b.jpg"); got != "https://cdn.example.com/static/uploads/chat/a%20b.jpg" {
		t.Errorf("public base URL = %q", got)
	}
}

func TestKeyFromURL(t *testing.T) {
	cfg := s3StorageConfig{Enabled: true, Bucket: "bkt", Region: "us-east-1", Prefix: "uploads"}

	key, ok := cfg.keyFromURL("https://bkt.s3.us-east-1.amazonaws.com/uploads/chat/a.jpg")
	if !ok || key != "uploads/chat/a.jpg" {
		t.Errorf("virtual-host parse = %q %v", key, ok)
	}

	cfg.PathStyle = true
	key, ok = cfg.keyFromURL("https://bkt.s3.us-east-1.amazonaws.com/bkt/uploads/chat/a.jpg")
	if !ok || key != "uploads/chat/a.jpg" {
		t.Errorf("path-style parse = %q %v", key, ok)
	}

	// 关闭开关后，历史地址仍应能被解析（桶名/域名即归属依据）
	off := cfg
	off.Enabled = false
	if _, ok := off.keyFromURL("https://bkt.s3.us-east-1.amazonaws.com/bkt/uploads/chat/a.jpg"); !ok {
		t.Error("disabled config should still parse its own bucket URLs")
	}

	// 外站地址必须拒绝
	if _, ok := cfg.keyFromURL("https://evil.example.com/bkt/uploads/chat/a.jpg"); ok {
		t.Error("foreign host must be rejected")
	}
	if _, ok := cfg.keyFromURL("javascript:alert(1)"); ok {
		t.Error("non-http scheme must be rejected")
	}
}

func TestStorageObjectNameLocal(t *testing.T) {
	name, ok := storageObjectName("/uploads/chat/chat_1_2_abcdef.jpg", "chat")
	if !ok || name != "chat_1_2_abcdef.jpg" {
		t.Errorf("local chat name = %q %v", name, ok)
	}
	if _, ok := storageObjectName("/uploads/chat/../etc/passwd", "chat"); ok {
		t.Error("traversal must be rejected")
	}
	if _, ok := storageObjectName("/uploads/chatfile/evil.exe", "chat"); ok {
		t.Error("wrong sub-prefix must be rejected")
	}
}

func TestImageContentType(t *testing.T) {
	cases := map[string]string{".jpg": "image/jpeg", ".png": "image/png", ".webp": "image/webp", "": "image/jpeg"}
	for ext, want := range cases {
		if got := imageContentType(ext); got != want {
			t.Errorf("imageContentType(%q) = %q, want %q", ext, got, want)
		}
	}
}

type fakeAPIError struct{ code string }

func (e fakeAPIError) Error() string                 { return e.code }
func (e fakeAPIError) ErrorCode() string             { return e.code }
func (e fakeAPIError) ErrorMessage() string          { return e.code }
func (e fakeAPIError) ErrorFault() smithy.ErrorFault { return smithy.FaultClient }

func TestS3IsNotFound(t *testing.T) {
	if !s3IsNotFound(fakeAPIError{code: "NoSuchKey"}) {
		t.Error("NoSuchKey should map to not found")
	}
	if !s3IsNotFound(fakeAPIError{code: "NotFound"}) {
		t.Error("NotFound should map to not found")
	}
	if !s3IsNotFound(errors.New("operation error S3: HeadObject, https response error StatusCode: 404")) {
		t.Error("StatusCode 404 should map to not found")
	}
	if s3IsNotFound(fakeAPIError{code: "AccessDenied"}) {
		t.Error("AccessDenied must not map to not found")
	}
	if s3IsNotFound(nil) {
		t.Error("nil must not map to not found")
	}
}
