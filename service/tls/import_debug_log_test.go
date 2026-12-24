package tls

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io/ioutil"
	"net/http"
	"strings"
	"testing"

	kitlog "github.com/go-kit/kit/log"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/volcengine/volc-sdk-golang/service/tls/innerlogger"
)

func TestImportTasksDoNotLogCredentials(t *testing.T) {
	saved := innerlogger.DefaultLogger
	t.Cleanup(func() { innerlogger.DefaultLogger = saved })
	var output bytes.Buffer
	innerlogger.DefaultLogger = innerlogger.NewLogger(&innerlogger.LoggerConfig{LogLevel: "debug"})
	innerlogger.DefaultLogger.Logger = kitlog.NewLogfmtLogger(&output)

	marker := uuid.New().String()
	create := &CreateImportTaskRequest{
		SourceType:       "elasticsearch",
		ImportSourceInfo: &ImportSourceInfo{EsSourceInfo: &EsSourceInfo{Password: marker}},
	}
	modify := &ModifyImportTaskRequest{
		SourceType:       "kafka",
		ImportSourceInfo: &ImportSourceInfo{KafkaSourceInfo: &KafkaSourceInfo{IsNeedAuth: true, Password: marker}},
	}
	modifyBody, err := json.Marshal(modify)
	require.NoError(t, err)
	modifyWithQuery := PathModifyImportTask + "?trace=1"
	for _, action := range []struct {
		name, method, uri string
		call              func(*LsClient) error
	}{
		{"create ES", http.MethodPost, PathCreateImportTask, func(client *LsClient) error {
			_, err := client.CreateImportTask(create)
			return err
		}},
		{"modify Kafka", http.MethodPut, PathModifyImportTask, func(client *LsClient) error {
			_, err := client.ModifyImportTask(modify)
			return err
		}},
		{"modify Kafka with query", http.MethodPut, modifyWithQuery, func(client *LsClient) error {
			resp, err := client.Request(http.MethodPut, modifyWithQuery, nil, map[string]string{"Content-Type": "application/json"}, modifyBody)
			if err != nil {
				return err
			}
			return resp.Body.Close()
		}},
	} {
		for _, code := range []int{http.StatusOK, http.StatusBadRequest} {
			t.Run(action.name+"/"+http.StatusText(code), func(t *testing.T) {
				output.Reset()
				client := newTestClient(rtFunc(func(req *http.Request) (*http.Response, error) {
					require.Equal(t, action.method, req.Method)
					require.Equal(t, action.uri, req.URL.RequestURI())
					body, err := ioutil.ReadAll(req.Body)
					require.NoError(t, err)
					require.True(t, bytes.Contains(body, []byte(marker)), "source value missing from request")
					require.NotEmpty(t, req.Header.Get("Authorization"))
					require.Equal(t, fmt.Sprintf("%x", sha256.Sum256(body)), req.Header.Get("X-Content-Sha256"))
					return &http.Response{
						StatusCode: code,
						Header:     make(http.Header),
						Body:       ioutil.NopCloser(strings.NewReader(`{"ErrorCode":"InvalidArgument","ErrorMessage":"mock error"}`)),
						Request:    req,
					}, nil
				}))
				err := action.call(client)
				if code == http.StatusOK {
					require.NoError(t, err)
				} else {
					require.Error(t, err)
				}
				require.True(t, strings.Contains(output.String(), "level=debug"), "expected Debug log")
				require.False(t, strings.Contains(output.String(), marker), "source value found in SDK logs")
			})
		}
	}
}
