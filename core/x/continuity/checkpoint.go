// Offline checkpoint verification for fresh laboratory chains. Not a genesis
// importer or a production recovery procedure. Never reads signing secrets.
package continuity

import (
	"bytes"
	"cosmossdk.io/core/store"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"math"
	s "tevra/x/continuity/state"
)

// GuardGenesisExport fails closed if any Continuity state could be omitted by
// Cosmos's standard module-genesis export. This also covers zero-balance accounts.
func GuardGenesisExport(kv store.KVStore, escrowZero bool) error {
	if !escrowZero {
		return errors.New("genesis export disabled: protected escrow would be lost; use verified full-state backup")
	}
	it, e := kv.Iterator(nil, nil)
	if e != nil {
		return e
	}
	defer it.Close()
	if it.Valid() {
		return errors.New("genesis export disabled: protected continuity state would be lost")
	}
	return it.Error()
}

const maxCheckpoint = 64 * 1024 * 1024
const maxRecords = 100000

// Canonical account data, no private keys. Height is the exact committed state height.
type CheckpointRow struct {
	ID   s.ID
	Data []byte
}
type Checkpoint struct {
	Version       uint64
	Chain         string
	Height, Total uint64
	Rows          []CheckpointRow
}

func exportCheckpoint(r kvRows, h, escrow uint64) ([]byte, [32]byte, error) {
	if h == 0 {
		return nil, [32]byte{}, errors.New("height required")
	}
	n, e := r.ReadTotal()
	if e != nil {
		return nil, [32]byte{}, e
	}
	if n != escrow {
		return nil, [32]byte{}, errors.New("escrow differs from aggregate")
	}
	if e = auditRows(r, h); e != nil {
		return nil, [32]byte{}, e
	}
	cp := Checkpoint{Version: 1, Chain: s.Chain, Height: h, Total: n, Rows: []CheckpointRow{}}
	it, e := r.kv.Iterator(rowPrefix, []byte("continuity-v2/account0"))
	if e != nil {
		return nil, [32]byte{}, e
	}
	defer it.Close()
	size := 0
	for ; it.Valid(); it.Next() {
		key := it.Key()
		var id s.ID
		copy(id[:], key[len(rowPrefix):])
		b := bytes.Clone(it.Value())
		size += len(b)*2 + 256
		if size > maxCheckpoint || len(cp.Rows) >= maxRecords {
			return nil, [32]byte{}, errors.New("offline checkpoint too large; use full DB backup")
		}
		cp.Rows = append(cp.Rows, CheckpointRow{id, b})
	}
	if e = it.Error(); e != nil {
		return nil, [32]byte{}, e
	}
	raw, e := json.Marshal(cp)
	if e != nil || len(raw) > maxCheckpoint {
		return nil, [32]byte{}, errors.New("checkpoint encoding size")
	}
	return raw, sha256.Sum256(raw), nil
}

// verifyCheckpoint requires a trusted digest, chain, exact height and independent
// bank escrow amount. Returns public records, NOT an instruction to install them.
func verifyCheckpoint(raw []byte, expected [32]byte, height, escrow uint64) (Checkpoint, error) {
	var cp Checkpoint
	invalid := func(e string) (Checkpoint, error) { return Checkpoint{}, errors.New(e) }
	if len(raw) == 0 || len(raw) > maxCheckpoint || sha256.Sum256(raw) != expected {
		return invalid("checkpoint digest or size")
	}
	if e := json.Unmarshal(raw, &cp); e != nil {
		return Checkpoint{}, e
	}
	if cp.Version != 1 || cp.Chain != s.Chain || cp.Height == 0 || cp.Height != height || cp.Total != escrow || len(cp.Rows) > maxRecords || cp.Rows == nil {
		return invalid("checkpoint chain/height/escrow")
	}
	canonical, e := json.Marshal(cp)
	if e != nil || !bytes.Equal(raw, canonical) {
		return invalid("noncanonical checkpoint")
	}
	seen := make(map[s.ID]bool, len(cp.Rows))
	var sum uint64
	var refs []s.ID
	var prev s.ID
	for i, row := range cp.Rows {
		if i > 0 && bytes.Compare(prev[:], row.ID[:]) >= 0 {
			return invalid("unsorted or duplicate row")
		}
		prev = row.ID
		n, target, e := s.AuditShardRow(row.ID, row.Data, height)
		if e != nil {
			return Checkpoint{}, e
		}
		if math.MaxUint64-sum < n {
			return invalid("overflow")
		}
		sum += n
		seen[row.ID] = true
		refs = append(refs, target...)
	}
	if sum != cp.Total {
		return invalid("checkpoint total mismatch")
	}
	for _, id := range refs {
		if !seen[id] {
			return invalid("missing reserve recipient")
		}
	}
	return cp, nil
}
