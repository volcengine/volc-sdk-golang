package tls

import (
	"bytes"
	"encoding/json"
	"io/ioutil"
	"net/http"
	"reflect"
	"testing"
)

const backFlowQueryNumbers = `{
	"Fields":[{"Column":"message"}],
	"Filters":[
		{"Field":"wide","Operator":"=","Value":9007199254740993},
		{"Field":"negative_wide","Operator":"=","Value":-9007199254740993},
		{"Field":"exact","Operator":"=","Value":9007199254740994},
		{"Field":"minimum","Operator":"=","Value":-9223372036854775808},
		{"Field":"highest","Operator":"=","Value":9223372036854775807},
		{"Field":"sizes","Operator":"IN","Values":[9007199254740993,-9007199254740993,1152921504606846976,0,-7,1.125,"",false,null]},
		{"Field":"labels","Operator":"IN","Values":["","9007199254740993"]},
		{"Field":"missing","Operator":"IS NULL","Value":null,"Values":[]}
	]
}`

func assertBackFlowQueryNumberTypes(t *testing.T, query *LogBackFlowQueryParams) {
	t.Helper()
	if query == nil || len(query.Filters) != 8 {
		t.Fatalf("unexpected query parameters: %+v", query)
	}
	want := []interface{}{
		json.Number("9007199254740993"), json.Number("-9007199254740993"), float64(9007199254740994),
		json.Number("-9223372036854775808"), json.Number("9223372036854775807"),
	}
	for i, expected := range want {
		if got := query.Filters[i].Value; !reflect.DeepEqual(got, expected) {
			t.Errorf("%s value: got %T(%v), want %T(%v)", query.Filters[i].Field, got, got, expected, expected)
		}
	}
	sizes := query.Filters[5]
	wantSizes := []interface{}{
		json.Number("9007199254740993"), json.Number("-9007199254740993"), json.Number("1152921504606846976"),
		float64(0), float64(-7), 1.125, "", false, nil,
	}
	if !reflect.DeepEqual(sizes.ValuesAny, wantSizes) || sizes.Values != nil {
		t.Errorf("sizes: ValuesAny=%#v, Values=%#v", sizes.ValuesAny, sizes.Values)
	}
	if got := query.Filters[6].Values; !reflect.DeepEqual(got, []string{"", "9007199254740993"}) {
		t.Errorf("legacy string Values = %#v", got)
	}
	if missing := query.Filters[7]; missing.Value != nil || len(missing.ValuesAny) != 0 {
		t.Errorf("unexpected null/empty interpretation: %#v", missing)
	}
}

func assertBackFlowQueryNumberWire(t *testing.T, wire []byte) {
	t.Helper()
	exactJSON := func(raw []byte) interface{} {
		t.Helper()
		reader := json.NewDecoder(bytes.NewReader(raw))
		reader.UseNumber()
		var value interface{}
		if err := reader.Decode(&value); err != nil {
			t.Fatal(err)
		}
		return value
	}
	want := exactJSON([]byte(backFlowQueryNumbers)).(map[string]interface{})
	empty := want["Filters"].([]interface{})[7].(map[string]interface{})
	delete(empty, "Value")
	delete(empty, "Values")
	got := exactJSON(wire)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("query changed during JSON re-encoding: %s", wire)
	}
}

func TestBackFlowFilterNumbersOnRequestAndResponse(t *testing.T) {
	createJSON := `{
		"TaskName":"precision-test","BackFlowStartTime":1700000000,
		"LogBackFlowTaskSource":{"SourceType":"Topic","LogBackFlowTaskTopicSource":{
			"ProjectId":"c7e0e442-19bf-4fb3-b547-5992fb8b0001","TopicID":"c7e0e442-19bf-4fb3-b547-5992fb8b0002"}},
		"ETLTaskInfo":{"Script":"f_set(\"message\",\"ok\")","TargetResources":[{
			"Alias":"output","TopicId":"c7e0e442-19bf-4fb3-b547-5992fb8b0003"}]},
		"QueryParams":` + backFlowQueryNumbers + `}`
	modifyJSON := `{
		"TaskId":"c7e0e442-19bf-4fb3-b547-5992fb8b0004",
		"ETLTaskInfo":{"Script":"f_set(\"message\",\"ok\")","TargetResources":[{
			"Alias":"output","TopicId":"c7e0e442-19bf-4fb3-b547-5992fb8b0003"}]},
		"QueryParams":` + backFlowQueryNumbers + `}`
	var create CreateLogBackFlowTaskRequest
	if err := json.Unmarshal([]byte(createJSON), &create); err != nil {
		t.Fatal(err)
	}
	var modify ModifyLogBackFlowTaskRequest
	if err := json.Unmarshal([]byte(modifyJSON), &modify); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, method, path string
		query              *LogBackFlowQueryParams
		invoke             func(*LsClient) error
	}{
		{"create", http.MethodPost, PathCreateLogBackFlowTask, create.QueryParams, func(c *LsClient) error {
			_, err := c.CreateLogBackFlowTask(&create)
			return err
		}},
		{"modify", http.MethodPut, PathModifyLogBackFlowTask, modify.QueryParams, func(c *LsClient) error {
			_, err := c.ModifyLogBackFlowTask(&modify)
			return err
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assertBackFlowQueryNumberTypes(t, tc.query)
			c := alignClient(t, func(r *http.Request) {
				if r.Method != tc.method || r.URL.Path != tc.path || r.Header.Get("Authorization") == "" {
					t.Fatalf("unexpected signed request: %s %s", r.Method, r.URL.Path)
				}
				raw, err := ioutil.ReadAll(r.Body)
				if err != nil {
					t.Fatal(err)
				}
				var body struct{ QueryParams json.RawMessage }
				if err := json.Unmarshal(raw, &body); err != nil {
					t.Fatal(err)
				}
				assertBackFlowQueryNumberWire(t, body.QueryParams)
			}, `{"TaskId":"created"}`)
			if err := tc.invoke(c); err != nil {
				t.Fatal(err)
			}
		})
	}
	t.Run("describe", func(t *testing.T) {
		raw := `{"Total":1,"LogBackFlowTasks":[{"TaskId":"task","QueryParams":` + backFlowQueryNumbers + `}]}`
		c := alignClient(t, func(r *http.Request) {
			if r.Method != http.MethodGet || r.URL.Path != PathDescribeLogBackFlowTasks || r.Header.Get("Authorization") == "" {
				t.Fatalf("unexpected signed request: %s %s", r.Method, r.URL.Path)
			}
		}, raw)
		result, err := c.DescribeLogBackFlowTasks(&DescribeLogBackFlowTasksRequest{})
		if err != nil {
			t.Fatal(err)
		}
		if len(result.LogBackFlowTasks) != 1 {
			t.Fatalf("unexpected response: %+v", result)
		}
		query := result.LogBackFlowTasks[0].QueryParams
		assertBackFlowQueryNumberTypes(t, query)
		encoded, err := json.Marshal(query)
		if err != nil {
			t.Fatal(err)
		}
		assertBackFlowQueryNumberWire(t, encoded)
	})
}

func TestBackFlowFilterNumbersInNestedJSON(t *testing.T) {
	raw := `{"Value":{"id":9007199254740993,"min":-9223372036854775808},"Values":[[9007199254740993,null],{"small":3.125}]}`
	var filter LogBackFlowQueryFilter
	if err := json.Unmarshal([]byte(raw), &filter); err != nil {
		t.Fatal(err)
	}
	obj := filter.Value.(map[string]interface{})
	list := filter.ValuesAny[0].([]interface{})
	if obj["id"] != json.Number("9007199254740993") || obj["min"] != json.Number("-9223372036854775808") ||
		list[0] != json.Number("9007199254740993") || list[1] != nil {
		t.Errorf("nested numbers: Value=%#v, Values=%#v", obj, filter.ValuesAny)
	}
	encoded, err := json.Marshal(filter)
	if err != nil {
		t.Fatal(err)
	}
	const want = `{"Value":{"id":9007199254740993,"min":-9223372036854775808},"Values":[[9007199254740993,null],{"small":3.125}]}`
	if string(encoded) != want {
		t.Errorf("nested request JSON: got %s, want %s", encoded, want)
	}
}

func TestBackFlowFilterNumbersWithDecimalAndExponent(t *testing.T) {
	const data = `{"Values":[9007199254740993.0,9.007199254740993e15,9007199254740994.0,9007199254740993.25,0.25]}`
	var filter LogBackFlowQueryFilter
	if err := json.Unmarshal([]byte(data), &filter); err != nil {
		t.Fatal(err)
	}
	want := []interface{}{
		json.Number("9007199254740993.0"), json.Number("9.007199254740993e15"), float64(9007199254740994),
		json.Number("9007199254740993.25"), float64(0.25),
	}
	if !reflect.DeepEqual(filter.ValuesAny, want) {
		t.Fatalf("number values: got %#v, want %#v", filter.ValuesAny, want)
	}
	encoded, err := json.Marshal(filter)
	if err != nil {
		t.Fatal(err)
	}
	const wire = `{"Values":[9007199254740993.0,9.007199254740993e15,9007199254740994,9007199254740993.25,0.25]}`
	if string(encoded) != wire {
		t.Fatalf("wire numbers: got %s, want %s", encoded, wire)
	}
	if err := filter.UnmarshalJSON([]byte(data + " {}")); err == nil {
		t.Fatal("accepted trailing JSON")
	}
}

func TestBackFlowFilterStringValuesCanBeEditedBeforeModify(t *testing.T) {
	const describe = `{"LogBackFlowTasks":[{"TaskId":"existing",
		"ETLTaskInfo":{"Script":"f_set(\"message\",\"ok\")","TargetResources":[{"Alias":"output","TopicId":"target"}]},
		"QueryParams":{"Fields":[{"Column":"message"}],"Filters":[
			{"Field":"env","Operator":"IN","Values":["original","keep"]},
			{"Field":"id","Operator":"NOT IN","Values":[9007199254740993,"keep"]}
		]}}]}`
	reader := alignClient(t, func(r *http.Request) {
		if r.URL.Path != PathDescribeLogBackFlowTasks {
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
	}, describe)
	result, err := reader.DescribeLogBackFlowTasks(&DescribeLogBackFlowTasksRequest{})
	if err != nil {
		t.Fatal(err)
	}
	task := result.LogBackFlowTasks[0]
	task.QueryParams.Filters[0].Values[0] = "changed"
	writer := alignClient(t, func(r *http.Request) {
		if r.URL.Path != PathModifyLogBackFlowTask {
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
		var body struct {
			QueryParams struct {
				Filters []struct{ Values json.RawMessage }
			}
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		filters := body.QueryParams.Filters
		if got := string(filters[0].Values); got != `["changed","keep"]` {
			t.Errorf("edited filter sent as %s", got)
		}
		if got := string(filters[1].Values); got != `[9007199254740993,"keep"]` {
			t.Errorf("mixed filter sent as %s", got)
		}
	}, `{}`)
	if _, err := writer.ModifyLogBackFlowTask(&ModifyLogBackFlowTaskRequest{
		TaskID: task.TaskID, ETLTaskInfo: task.ETLTaskInfo, QueryParams: task.QueryParams,
	}); err != nil {
		t.Fatal(err)
	}
}
