package mempool

import (
	"context"
	"encoding/hex"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/ethereum/go-ethereum/core/types"
)

type staticRoundTripper struct {
	status int
	body   string
}

func (s staticRoundTripper) RoundTrip(*http.Request) (*http.Response, error) {
	return &http.Response{
		StatusCode: s.status,
		Header:     make(http.Header),
		Body:       io.NopCloser(strings.NewReader(s.body)),
	}, nil
}

// mempoolPlaceholder returns a signed placeholder and the JSON an Ethereum node
// serves for it, which leaves out the signed bytes.
func mempoolPlaceholder(t *testing.T) (raw, asJSON string) {
	t.Helper()
	signed, _, err := signMockPlaceholderTx(1, buildPlaceholderCalldata(5, "0xabc", 100_000, []byte("ciphertext")), "7", 0)
	if err != nil {
		t.Fatal(err)
	}
	var tx types.Transaction
	if err := tx.UnmarshalBinary(signed); err != nil {
		t.Fatal(err)
	}
	encoded, err := tx.MarshalJSON()
	if err != nil {
		t.Fatal(err)
	}
	return "0x" + hex.EncodeToString(signed), string(encoded)
}

func TestPublicRPCClientFetch(t *testing.T) {
	placeholderRaw, placeholderJSON := mempoolPlaceholder(t)
	body := `{
  "jsonrpc":"2.0",
  "id":1,
  "result":{
    "transactions":[
      {
        "hash":"0xabc",
        "from":"0x111",
        "to":"0x222",
        "nonce":"0x1",
        "gas":"0x5208",
        "input":"0x",
        "gasPrice":"0x64"
      },
      ` + placeholderJSON + `
    ]
  }
}`
	client := NewPublicRPCClient("http://example", &http.Client{Transport: staticRoundTripper{status: 200, body: body}})

	txs, err := client.Fetch(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(txs) != 2 {
		t.Fatalf("expected 2 txs, got %d", len(txs))
	}
	if txs[0].Kind != TxKindPlaintext {
		t.Fatalf("expected plaintext first tx")
	}
	if txs[1].Kind != TxKindPlaceholder {
		t.Fatalf("expected placeholder second tx")
	}
	if txs[1].Placeholder == nil || txs[1].Placeholder.RequestedGas != 100_000 {
		t.Fatalf("expected parsed placeholder gas=100000")
	}
	if txs[1].PlaceholderTxRaw != placeholderRaw || txs[0].PlaceholderTxRaw != "" {
		t.Fatalf("signed placeholder was not rebuilt from the RPC fields: %q", txs[1].PlaceholderTxRaw)
	}
}

func TestPublicRPCClientFetchNilPendingBlock(t *testing.T) {
	client := NewPublicRPCClient("http://example", &http.Client{Transport: staticRoundTripper{status: 200, body: `{"jsonrpc":"2.0","id":1,"result":null}`}})

	txs, err := client.Fetch(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(txs) != 0 {
		t.Fatalf("expected empty tx list")
	}
}
