// Package transferledger demonstrates model-based testing of bounded
// account transfers with fuzztape/model.
//
// The tests pair the ledger against an independent array model via
// model.Pair, model.Op, and model.Equal, verifying account count, per-account
// bounds, cumulative balance conservation, and snapshot equality after every
// operation.
package transferledger
