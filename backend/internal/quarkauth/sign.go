package quarkauth

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"

	"github.com/aliyun/alibabacloud-oss-go-sdk-v2/oss/credentials"
	"github.com/aliyun/alibabacloud-oss-go-sdk-v2/oss/signer"
)

// Both the service and the backup process sign the original object key, including
// any conditional-write headers. Credentials stay in the caller's environment.
func signV4(req *http.Request, bucket, key string) error {
	region, product := os.Getenv("OSS_REGION"), "oss"
	if region == "" {
		return fmt.Errorf("V4 requires OSS_REGION")
	}
	return (&signer.SignerV4{}).Sign(req.Context(), &signer.SigningContext{
		Product: &product, Region: &region, Bucket: &bucket, Key: &key, Request: req,
		Credentials: &credentials.Credentials{AccessKeyID: os.Getenv("OSS_ACCESS_KEY_ID"), AccessKeySecret: os.Getenv("OSS_ACCESS_KEY_SECRET"), SecurityToken: os.Getenv("OSS_SECURITY_TOKEN")},
	})
}

// SignBackupRequest supplies signed headers to the standard-library backup tool.
func SignBackupRequest(r io.Reader, w io.Writer) error {
	var input struct {
		Method, URL, Key string
		Headers          map[string]string
	}
	if err := json.NewDecoder(r).Decode(&input); err != nil {
		return err
	}
	req, err := http.NewRequest(input.Method, input.URL, nil)
	if err != nil {
		return err
	}
	for k, v := range input.Headers {
		req.Header.Set(k, v)
	}
	if err = signV4(req, os.Getenv("OSS_BUCKET"), input.Key); err != nil {
		return err
	}
	out := map[string]string{}
	for k := range req.Header {
		out[k] = req.Header.Get(k)
	}
	return json.NewEncoder(w).Encode(out)
}
