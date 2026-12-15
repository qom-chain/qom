package eip712

import (
	"fmt"
	"math/rand"
	"strings"
	"testing"
	"time"

	"github.com/tidwall/gjson"
)

// upstream algorithm, verbatim
func oldFlattenPayloadMessages(payload gjson.Result) (gjson.Result, int, error) {
	flattened := payload
	var err error
	msgs, err := getPayloadMessages(payload)
	if err != nil {
		return gjson.Result{}, 0, err
	}
	for i, msg := range msgs {
		flattened, err = payloadWithNewMessage(flattened, msg, i)
		if err != nil {
			return gjson.Result{}, 0, err
		}
	}
	flattened, err = payloadWithoutMsgsField(flattened)
	if err != nil {
		return gjson.Result{}, 0, err
	}
	return flattened, len(msgs), nil
}

func ws(r *rand.Rand) string { return []string{"", "", " ", "\n  ", "\t"}[r.Intn(5)] }

func randMsg(r *rand.Rand) string {
	switch r.Intn(12) {
	case 0:
		return "123"
	case 1:
		return "\"str\""
	case 2:
		return "{}"
	}
	return fmt.Sprintf("{%s\"type\"%s:%s\"cosmos-sdk/MsgSend\",\"value\":{\"amount\":[{\"denom\":\"aqom\",\"amount\":\"%d\"}],\"n\":{\"x\":[1,2,{\"y\":null}]}}%s}", ws(r), ws(r), ws(r), r.Intn(1000), ws(r))
}

func randPayload(r *rand.Rand) string {
	n := r.Intn(8)
	if r.Intn(10) == 0 {
		n = r.Intn(60)
	}
	var msgs []string
	for i := 0; i < n; i++ {
		msgs = append(msgs, randMsg(r))
	}
	msgsVal := "[" + ws(r) + strings.Join(msgs, ","+ws(r)) + ws(r) + "]"
	switch r.Intn(15) {
	case 0:
		msgsVal = "null"
	case 1:
		msgsVal = "{}"
	}
	fields := []string{
		"\"account_number\":" + ws(r) + "\"7\"",
		"\"chain_id\":\"qom_33303-1\"",
		"\"fee\":{\"amount\":[],\"gas\":\"200000\"}",
		"\"memo\":\"m}{\\\"x\"",
		"\"sequence\":\"1\"",
	}
	if r.Intn(4) != 0 {
		fields = append(fields, "\"msgs\":"+ws(r)+msgsVal)
	}
	if r.Intn(12) == 0 {
		fields = append(fields, fmt.Sprintf("\"msg%d\":{}", r.Intn(4)))
	}
	r.Shuffle(len(fields), func(i, j int) { fields[i], fields[j] = fields[j], fields[i] })
	return "{" + ws(r) + strings.Join(fields, ","+ws(r)) + ws(r) + "}" + ws(r)
}

func TestQOMFlattenPayloadMessagesEquivalence(t *testing.T) {
	r := rand.New(rand.NewSource(7))
	for it := 0; it < 100000; it++ {
		raw := randPayload(r)
		if !gjson.Valid(raw) {
			t.Fatalf("generator produced invalid JSON: %s", raw)
		}
		p := gjson.Parse(raw)
		wantP, wantN, wantErr := oldFlattenPayloadMessages(p)
		gotP, gotN, gotErr := FlattenPayloadMessages(p)
		if (wantErr == nil) != (gotErr == nil) || (wantErr != nil && wantErr.Error() != gotErr.Error()) {
			t.Fatalf("error mismatch for %s: old=%v new=%v", raw, wantErr, gotErr)
		}
		if wantErr == nil && (wantP.Raw != gotP.Raw || wantN != gotN) {
			t.Fatalf("output mismatch for %s:\nold=%s\nnew=%s", raw, wantP.Raw, gotP.Raw)
		}
	}
}

func TestQOMFlattenPayloadMessagesLinear(t *testing.T) {
	var msgs []string
	for i := 0; i < 7400; i++ {
		msgs = append(msgs, fmt.Sprintf("{\"type\":\"cosmos-sdk/MsgSend\",\"value\":{\"amount\":[{\"amount\":\"%d\",\"denom\":\"aqom\"}],\"from_address\":\"cosmos1abc\",\"to_address\":\"cosmos1abc\"}}", i))
	}
	raw := "{\"account_number\":\"1\",\"chain_id\":\"qom_33303-1\",\"fee\":{},\"memo\":\"\",\"msgs\":[" + strings.Join(msgs, ",") + "],\"sequence\":\"1\"}"
	start := time.Now()
	_, n, err := FlattenPayloadMessages(gjson.Parse(raw))
	if err != nil || n != 7400 {
		t.Fatal(err)
	}
	t.Logf("7,400 messages (%d bytes) flattened in %v", len(raw), time.Since(start))
	start = time.Now()
	mp, err := createEIP712MessagePayload([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := createEIP712Types(mp); err != nil {
		t.Fatal(err)
	}
	t.Logf("7,400 messages: payload + types in %v", time.Since(start))
}
