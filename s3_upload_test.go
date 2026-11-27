package main

import (
	"context"
	"net/url"
	"strings"
	"testing"
)

func TestPresignUserGalleryUploadUsesUserScopedKey(t *testing.T) {
	cfg := s3StorageConfig{
		Enabled:    true,
		PathStyle:  true,
		Endpoint:   "https://account.r2.cloudflarestorage.com",
		Region:     "auto",
		Bucket:     "my-bucket",
		AccessKey:  "test-access-key",
		SecretKey:  "test-secret-key",
		PublicBase: "https://pub.example.r2.dev",
		Prefix:     "uploads",
	}
	result, err := presignUserUpload(context.Background(), cfg, 42, s3UploadPresignRequest{
		Kind:        "gallery",
		Filename:    "portrait.jpg",
		ContentType: "image/jpeg",
		Size:        128,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !result.Enabled || result.Method != "PUT" {
		t.Fatalf("unexpected upload mode: %+v", result)
	}
	if !strings.HasPrefix(result.URL, "https://pub.example.r2.dev/uploads/gallery/42/") {
		t.Fatalf("public URL is not scoped to the user's gallery: %q", result.URL)
	}
	if !strings.HasSuffix(result.Filename, ".jpg") {
		t.Fatalf("file extension was not preserved: %q", result.Filename)
	}

	parsed, err := url.Parse(result.UploadURL)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Host != "account.r2.cloudflarestorage.com" || !strings.HasPrefix(parsed.Path, "/my-bucket/uploads/gallery/42/") {
		t.Fatalf("presigned URL escaped the configured bucket or user prefix: %q", result.UploadURL)
	}
	if parsed.Query().Get("X-Amz-Algorithm") != "AWS4-HMAC-SHA256" || parsed.Query().Get("X-Amz-Expires") != "300" {
		t.Fatalf("presigned URL is missing signature or expiry: %q", result.UploadURL)
	}
	if result.Headers["Content-Type"] != "image/jpeg" {
		t.Fatalf("signed content type not returned to client: %#v", result.Headers)
	}
}

func TestPresignUserChatFileAllowsUnrestrictedExtension(t *testing.T) {
	cfg := s3StorageConfig{
		Enabled:    true,
		PathStyle:  true,
		Endpoint:   "https://account.r2.cloudflarestorage.com",
		Region:     "auto",
		Bucket:     "my-bucket",
		AccessKey:  "test-access-key",
		SecretKey:  "test-secret-key",
		PublicBase: "https://pub.example.r2.dev",
		Prefix:     "uploads",
	}
	result, err := presignUserUpload(context.Background(), cfg, 42, s3UploadPresignRequest{
		Kind:        "chatfile",
		Filename:    "payload.exe",
		ContentType: "application/x-msdownload",
		Size:        128,
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Ext != ".exe" || !strings.HasPrefix(result.Filename, "file_42_") {
		t.Fatalf("chat file key did not preserve the name extension and user scope: %+v", result)
	}
	if result.Headers["Content-Type"] != chatFileContentType() {
		t.Fatalf("chat file must be uploaded as a download-only binary: %#v", result.Headers)
	}
	if result.Headers["Content-Disposition"] == "" {
		t.Fatalf("chat file is missing the attachment disposition: %#v", result.Headers)
	}
}
