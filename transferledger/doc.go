// Package transferledger demonstrates model-based testing of bounded
// account transfers with fuzztape and fuzztape/model.
//
// The tests pair the ledger with an independent array model in a
// model.Pair. Each op draws its argument once, records it with
// fuzztape.NewRecordedOp, applies it to both sides, and compares their
// results; Check verifies account count, per-account bounds, balance
// conservation, and model.Equal snapshot equality after every op.
package transferledger
