"""SQLite reference intent store for isolated rehearsals.

The file is durable across process restarts on the same volume, NOT across
ephemeral Actions runners. A future remote journal adapter must preserve the
same reservation and CAS semantics before any production mutation is enabled.
"""
from __future__ import annotations

from contextlib import contextmanager
import json
import sqlite3
from pathlib import Path

import release_intent as intent
import release_version_plan as policy


class SQLiteStore:
    def __init__(self, path):
        self.path = Path(path)
        self.db = sqlite3.connect(self.path, timeout=15, isolation_level=None)
        self.db.execute("PRAGMA journal_mode=WAL")
        self.db.execute("PRAGMA synchronous=FULL")
        self.db.execute("""CREATE TABLE IF NOT EXISTS intents (
            id TEXT PRIMARY KEY, tag TEXT UNIQUE, revision INTEGER NOT NULL,
            record BLOB NOT NULL)""")

    def close(self):
        self.db.close()

    @contextmanager
    def locked(self):
        # Separate cross-process writer lock held across read/advance; journal
        # transitions commit independently so lost replies preserve pending state.
        import fcntl
        with self.path.with_suffix(self.path.suffix + ".lock").open("a+b") as lock:
            fcntl.flock(lock, fcntl.LOCK_EX)
            try:
                yield
            finally:
                fcntl.flock(lock, fcntl.LOCK_UN)

    @contextmanager
    def transaction(self):
        self.db.execute("BEGIN IMMEDIATE")
        try:
            yield
            self.db.execute("COMMIT")
        except BaseException:
            self.db.execute("ROLLBACK")
            raise

    def get(self, key):
        row = self.db.execute("SELECT record FROM intents WHERE id=?", (key,)).fetchone()
        return intent.validate_intent(json.loads(row[0])) if row else None

    def reserved_tags(self):
        return [r[0] for r in self.db.execute("SELECT tag FROM intents WHERE tag IS NOT NULL ORDER BY tag")]

    def create_or_get(self, row):
        intent.validate_intent(row)
        tag = row["plan"].get("tag")
        with self.transaction():
            match = self.db.execute("SELECT record FROM intents WHERE id=? OR tag=?",
                                    (row["intent_id"], tag)).fetchone()
            if match:
                return intent.validate_intent(json.loads(match[0]))
            retired=[intent.validate_intent(json.loads(r[0])) for r in self.db.execute(
                "SELECT record FROM intents WHERE tag IS NULL")]
            expected=sorted(r["intent_id"] for r in retired if r["state"]=="RETIRED" and r["plan"].get("tag")==tag)
            policy.require(row["plan"].get("retired_predecessors",[])==expected,"retired reservation lineage missing")
            self.db.execute("INSERT INTO intents VALUES(?,?,?,?)",
                            (row["intent_id"], tag, row["revision"], policy.json_bytes(row)))
        return row

    def cas(self, key, revision, row):
        intent.validate_intent(row)
        policy.require(row["intent_id"] == key and row["revision"] == revision+1,
                       "invalid journal transition")
        with self.transaction():
            old=self.get(key)
            policy.require(old is not None and old["revision"]==revision,"stale revision")
            intent.validate_successor(old,row)
            result = self.db.execute("UPDATE intents SET revision=?, record=?, tag=? WHERE id=? AND revision=?",
                                     (row["revision"], policy.json_bytes(row), None if row["state"]=="RETIRED" else row["plan"].get("tag"), key, revision))
            policy.require(result.rowcount == 1, "stale revision")


def resume(store, api, key):
    """One serialized stage from the original durable record, not caller state."""
    with store.locked():
        row = store.get(key)
        policy.require(row is not None, "unknown intent")
        return intent.advance(store, api, row)
