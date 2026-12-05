package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/tendstead/vision-bill/internal/domain"
)

type importCase struct {
	photoPaths []string
	reference  []byte
}

func runImport(args []string) error {
	flags := flag.NewFlagSet("import", flag.ContinueOnError)
	dir := flags.String("case", "", "Generated manifest file, or a directory containing exactly one case")
	target := flags.String("url", "http://127.0.0.1:8080", "Vision Bill test instance URL")
	clean := flags.Bool("clean", false, "Upload the clean image instead of the photo views")
	apply := flags.Bool("apply", false, "Upload, apply the expected extraction, and verify in the test instance")
	timeout := flags.Duration("timeout", 10*time.Minute, "Time allowed for upload, extraction, and verification")
	if err := flags.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return nil
		}
		return err
	}
	if *dir == "" || *timeout <= 0 {
		return fmt.Errorf("supply -case and a positive -timeout")
	}
	base, err := url.Parse(*target)
	if err != nil || base.Hostname() == "" || (base.Scheme != "http" && base.Scheme != "https") ||
		base.User != nil || base.RawQuery != "" || base.Fragment != "" {
		return fmt.Errorf("supply an HTTP or HTTPS test instance URL without credentials or a query")
	}
	fixture, err := loadImportCase(*dir, *clean)
	if err != nil {
		return err
	}
	fmt.Printf("Target: %s\nUpload order: %s\n", base, strings.Join(fixture.photoPaths, ", "))
	if !*apply {
		fmt.Println("Preview only. -apply uploads the photos and can start the configured model.")
		return nil
	}
	username, password := os.Getenv("VB_USERNAME"), os.Getenv("VB_PASSWORD")
	if username == "" || password == "" {
		return fmt.Errorf("set VB_USERNAME and VB_PASSWORD for the test account")
	}
	journal, err := os.CreateTemp("", "vision-bill-receipt-import-*.jsonl")
	if err != nil {
		return err
	}
	defer journal.Close()
	fmt.Printf("Import record: %s\n", journal.Name())
	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()
	id, err := importFixture(ctx, importClient(), strings.TrimRight(base.String(), "/"), username, password, fixture, journal)
	if err != nil {
		return err
	}
	fmt.Printf("Verified receipt: %s\n", id)
	return nil
}

func loadImportCase(input string, clean bool) (importCase, error) {
	manifestPath, err := resolveImportManifest(input)
	if err != nil {
		return importCase{}, err
	}
	dir := filepath.Dir(manifestPath)
	prefix := strings.TrimSuffix(filepath.Base(manifestPath), "manifest.json")
	raw, err := os.ReadFile(manifestPath)
	if err != nil {
		return importCase{}, err
	}
	var manifest caseManifest
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return importCase{}, err
	}
	if manifest.Version != 1 {
		return importCase{}, fmt.Errorf("unsupported case manifest version %d", manifest.Version)
	}
	names := []string{manifest.Photo}
	if !clean && len(manifest.PhotoViews) != 0 {
		names = nil
		for _, view := range manifest.PhotoViews {
			names = append(names, view.Photo)
		}
	} else if !clean && manifest.PhotoVariant != nil {
		names[0] = manifest.PhotoVariant.Photo
	}
	if len(names) > 10 {
		return importCase{}, fmt.Errorf("Vision Bill accepts at most 10 photos per receipt")
	}
	var fixture importCase
	for _, name := range names {
		if name == "" || name != filepath.Base(name) || filepath.Ext(name) != ".png" {
			return importCase{}, fmt.Errorf("invalid case photo filename %q", name)
		}
		path := filepath.Join(dir, name)
		info, err := os.Stat(path)
		if err != nil {
			return importCase{}, err
		}
		if !info.Mode().IsRegular() || info.Size() == 0 || info.Size() > 20<<20 {
			return importCase{}, fmt.Errorf("invalid photo size or type for %s", name)
		}
		fixture.photoPaths = append(fixture.photoPaths, path)
	}
	fixture.reference, err = os.ReadFile(filepath.Join(dir, prefix+"expected.json"))
	if err != nil {
		return importCase{}, err
	}
	if _, issues := domain.ParseReceipt(fixture.reference, domain.Options{Update: true}); len(issues) != 0 {
		return importCase{}, fmt.Errorf("invalid expected receipt: %w", issues)
	}
	return fixture, nil
}

func resolveImportManifest(input string) (string, error) {
	info, err := os.Stat(input)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		name := filepath.Base(input)
		if name == "manifest.json" || strings.HasSuffix(name, "-manifest.json") {
			return input, nil
		}
		return "", fmt.Errorf("select a receipt manifest (for example photo01-manifest.json)")
	}
	entries, err := os.ReadDir(input)
	if err != nil {
		return "", err
	}
	var name string
	for _, entry := range entries {
		if entry.IsDir() || (entry.Name() != "manifest.json" && !strings.HasSuffix(entry.Name(), "-manifest.json")) {
			continue
		}
		if name != "" {
			return "", fmt.Errorf("%s contains multiple receipts; pass the specific manifest file with -case", input)
		}
		name = entry.Name()
	}
	if name == "" {
		return "", fmt.Errorf("%s has no receipt manifest", input)
	}
	return filepath.Join(input, name), nil
}

type imageStatus struct {
	ImageID   string `json:"image_id"`
	ReceiptID string `json:"receipt_id"`
	Status    string `json:"status"`
}

func importClient() *http.Client {
	jar, _ := cookiejar.New(nil)
	return &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

func importFixture(ctx context.Context, client *http.Client, base, user, password string, fixture importCase, log io.Writer) (string, error) {
	call := func(method, path, contentType string, body []byte) ([]byte, int, error) {
		request, err := http.NewRequestWithContext(ctx, method, base+path, bytes.NewReader(body))
		if err != nil {
			return nil, 0, err
		}
		if contentType != "" {
			request.Header.Set("Content-Type", contentType)
		}
		response, err := client.Do(request)
		if err != nil {
			return nil, 0, err
		}
		defer response.Body.Close()
		data, err := io.ReadAll(io.LimitReader(response.Body, (4<<20)+1))
		if err == nil && len(data) > 4<<20 {
			err = fmt.Errorf("response exceeds 4 MiB")
		}
		if err == nil && response.StatusCode/100 != 2 {
			err = fmt.Errorf("%s %s returned HTTP %d", method, path, response.StatusCode)
		}
		return data, response.StatusCode, err
	}
	credentials, err := json.Marshal(map[string]string{"username": user, "password": password})
	if err != nil {
		return "", err
	}
	if _, _, err := call("POST", "/api/v1/auth/login", "application/json", credentials); err != nil {
		return "", err
	}
	body, contentType, err := photoUpload(fixture.photoPaths)
	if err != nil {
		return "", err
	}
	data, statusCode, uploadErr := call("POST", "/api/v1/images?bypass_review=false", contentType, body)
	var status imageStatus
	if json.Unmarshal(data, &status) != nil || status.ImageID == "" {
		if uploadErr != nil {
			return "", fmt.Errorf("upload outcome could not be confirmed, check the test instance before retrying: %w", uploadErr)
		}
		return "", fmt.Errorf("upload returned no image ID, check the test instance before retrying")
	}
	imageID := status.ImageID
	record := json.NewEncoder(log)
	if err := record.Encode(map[string]string{"event": "uploaded", "image_id": imageID}); err != nil {
		return "", fmt.Errorf("uploaded image %s but could not save the import record: %w", imageID, err)
	}
	if uploadErr != nil && statusCode != http.StatusGatewayTimeout {
		return "", fmt.Errorf("image %s: %w", imageID, uploadErr)
	}
	for status.ReceiptID == "" {
		data, _, err := call("GET", "/api/v1/images/"+url.PathEscape(imageID), "", nil)
		if err != nil {
			return "", fmt.Errorf("checking image %s: %w", imageID, err)
		}
		status = imageStatus{}
		if err := json.Unmarshal(data, &status); err != nil {
			return "", err
		}
		if status.Status == "unreadable" || status.Status == "failed" {
			return "", fmt.Errorf("image %s is %s and has no receipt to verify", imageID, status.Status)
		}
		if status.ReceiptID == "" {
			select {
			case <-time.After(2 * time.Second):
			case <-ctx.Done():
				return "", fmt.Errorf("waiting for image %s: %w", imageID, ctx.Err())
			}
		}
	}
	receiptPath := "/api/v1/receipts/" + url.PathEscape(status.ReceiptID)
	prediction, _, err := call("GET", receiptPath, "", nil)
	if err != nil {
		return "", err
	}
	var existing struct {
		Receipt struct {
			ImageID string `json:"image_id"`
			Status  string `json:"status"`
		} `json:"receipt"`
	}
	if err := json.Unmarshal(prediction, &existing); err != nil || existing.Receipt.ImageID != imageID || existing.Receipt.Status != "unverified" {
		return "", fmt.Errorf("receipt %s is not an unverified extraction of image %s", status.ReceiptID, imageID)
	}
	if err := record.Encode(map[string]any{"event": "first-extraction", "receipt_id": status.ReceiptID,
		"prediction": json.RawMessage(prediction)}); err != nil {
		return "", err
	}
	if _, _, err := call("PUT", receiptPath, "application/json", fixture.reference); err != nil {
		return "", err
	}
	if _, _, err := call("POST", receiptPath+"/verify", "", nil); err != nil {
		return "", err
	}
	if err := record.Encode(map[string]string{"event": "verified", "receipt_id": status.ReceiptID}); err != nil {
		return "", fmt.Errorf("receipt %s verified but could not update the import record: %w", status.ReceiptID, err)
	}
	return status.ReceiptID, nil
}

func photoUpload(paths []string) ([]byte, string, error) {
	var body bytes.Buffer
	parts := multipart.NewWriter(&body)
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, "", err
		}
		part, err := parts.CreateFormFile("receipt", filepath.Base(path))
		if err != nil {
			return nil, "", err
		}
		if _, err := part.Write(data); err != nil {
			return nil, "", err
		}
	}
	if err := parts.Close(); err != nil {
		return nil, "", err
	}
	return body.Bytes(), parts.FormDataContentType(), nil
}
