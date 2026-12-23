package cli

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/jkratz55/nanaki/internal/cli/apiclient"
	"github.com/jkratz55/nanaki/internal/cli/output"
)

func TestDescribeDiagnostic(t *testing.T) {
	const at = `"2026-07-30T12:00:00Z"`
	tests := map[string]struct{ data, expected string }{
		"info": {`{"sections": {}, "raw": "# Server\r\nredis_version:8.12.2\r\n"}`, "# Server\nredis_version:8.12.2\n"},
		"slowlog": {
			`{"length": 12, "entries": [{"id": 1, "timestamp": ` + at + `, "durationMicros": 12345, "command": ["KEYS", "*"], "clientAddr": "10.0.0.7:1", "clientName": ""}]}`,
			"12 slow commands in the log, 1 shown\n" +
				"TIME                     DURATION  CLIENT      CLIENT NAME  COMMAND\n" +
				"2026-07-30 12:00:00 UTC  12.35 ms  10.0.0.7:1  -            KEYS *\n",
		},
		"latency": {
			`{"latest": [{"event": "fork", "timestamp": ` + at + `, "latestMs": 5, "maxMs": 20}], "doctor": "Fine.", "history": [{"timestamp": ` + at + `, "ms": 5}]}`,
			"EVENT  LAST SEEN                LATEST MS  LONGEST MS\nfork   2026-07-30 12:00:00 UTC          5          20\n" +
				"\nHistory\nTIME                     MS\n2026-07-30 12:00:00 UTC   5\n\nReport\nFine.\n",
		},
		"memory_stats": {
			`{"stats": {"peak.allocated": 9007199254740993, "db.0": {"overhead": 1.5}}}`,
			"db.0.overhead:   1.5\npeak.allocated:  9007199254740993\n",
		},
		"memory_doctor": {`{"report": "Sam, I am fine."}`, "Sam, I am fine.\n"},
		"client_list": {
			`{"total": 300, "clients": [{"id": "1", "addr": "10.0.0.7:1", "name": "api", "ageSeconds": 3600, "idleSeconds": 5, "db": 0, "cmd": "get", "flags": "N", "user": "default"}]}`,
			"300 clients connected, 1 shown\n" +
				"ADDRESS     NAME  CONNECTED FOR  IDLE FOR  DB  LAST COMMAND  FLAGS\n10.0.0.7:1  api              1h        5s   0  get           N\n",
		},
		"config": {`{"config": {"timeout": "0", "aclfile": ""}}`, "aclfile:\ntimeout:  0\n"},
		"sentinel": {
			`{"quorumOk": false, "master": {"ip": "10.0.0.1", "port": "6379", "flags": "master", "quorum": "2"}, "replicas": [{"ip": "10.0.0.2", "port": "6379", "flags": "slave"}], "sentinels": []}`,
			"Quorum:            too few Sentinels for a failover\nMaster:            10.0.0.1:6379\nState:             master\nSentinels needed:  2\n" +
				"\nReplicas\nADDRESS        STATE  LINK  OFFSET\n10.0.0.2:6379  slave  -     -\n",
		},
		"ping": {
			`{"pods": [{"pod": "orders-0", "role": "master", "reachable": true, "latencyMicros": 250}, {"pod": "orders-1", "role": "", "reachable": false, "latencyMicros": null}]}`,
			"POD       ROLE    STATE               TIME\norders-0  master  answers          0.25 ms\norders-1  -       does not answer        -\n",
		},
		"events": {
			`{"events": [{"type": "Warning", "reason": "BackOff", "message": "restarting", "object": "Pod/orders-0", "count": 3, "firstSeen": null, "lastSeen": ` + at + `}]}`,
			"LAST SEEN                TYPE     REASON   OBJECT        COUNT  MESSAGE\n2026-07-30 12:00:00 UTC  Warning  BackOff  Pod/orders-0      3  restarting\n",
		},
		"logs": {`{"pod": "a", "container": "b", "lines": ["one"], "truncated": true}`, "(There is more, which is too long to be shown.)\none\n"},
		"news": {`{}`, "This version of nanaki does not understand the result. Use -o json to see it.\n"},
	}
	for kind, test := range tests {
		t.Run(kind, func(t *testing.T) {
			var result apiclient.OperationResult
			assert.NoError(t, result.UnmarshalJSON([]byte(`{"kind": "`+kind+`", "collectedAt": `+at+`, "pod": null, "data": `+test.data+`}`)))
			var out bytes.Buffer
			describeDiagnostic(output.NewPrinter(&out, false), result)
			assert.Equal(t, test.expected, out.String())
		})
	}
}
