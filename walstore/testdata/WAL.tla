---------------------------- MODULE WAL ----------------------------
(* A key-value store backed by a write-ahead log, as walstore.Store
   promises to behave.

   Put and Delete append a record and apply it. Sync makes every
   record written so far durable. A crash loses some of the records
   written since the last Sync, but only from the end: the store comes
   back holding the contents as of the last Sync plus some prefix of
   the records written after it, in order. A record that survives
   implies that every record before it survived too.

   Only kv is observable. synced and pending are ghost variables the
   checker reconstructs from the actions, and Crash leaves the length
   of the surviving prefix open: any n that makes kv' match what the
   store reports is a legal crash. *)
EXTENDS Naturals, Sequences

VARIABLES
    kv,      \* the contents, as Get and Snapshot see them
    synced,  \* the contents as of the last Sync (ghost)
    pending  \* the records written since the last Sync, oldest first (ghost)

vars == <<kv, synced, pending>>

Apply(m, r) ==
    IF r.del
    THEN [k \in DOMAIN m \ {r.key} |-> m[k]]
    ELSE [k \in DOMAIN m \cup {r.key} |-> IF k = r.key THEN r.val ELSE m[k]]

RECURSIVE Replay(_, _)
Replay(m, log) == IF log = <<>> THEN m ELSE Replay(Apply(m, Head(log)), Tail(log))

Init ==
    /\ kv = <<>>
    /\ synced = <<>>
    /\ pending = <<>>

Write(r) ==
    /\ pending' = Append(pending, r)
    /\ kv' = Apply(kv, r)
    /\ UNCHANGED synced

Put(k, v) == Write([key |-> k, val |-> v, del |-> FALSE])

Delete(k) == Write([key |-> k, val |-> "", del |-> TRUE])

Get(k, v, ok) ==
    /\ ok = (k \in DOMAIN kv)
    /\ (ok => v = kv[k]) /\ (~ok => v = "")
    /\ UNCHANGED vars

Sync ==
    /\ synced' = kv
    /\ pending' = <<>>
    /\ UNCHANGED kv

\* A clean close syncs.
Close == Sync

\* The crash-prefix contract. Whatever survived is on the volume and
\* durable from here on, so it becomes the new synced state.
Crash ==
    \E n \in 0..Len(pending) :
        /\ kv' = Replay(synced, SubSeq(pending, 1, n))
        /\ synced' = kv'
        /\ pending' = <<>>
====================================================================
