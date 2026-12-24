import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";
import { runInNewContext } from "node:vm";

const script = readFileSync(new URL("review-pull.js", import.meta.url), "utf8");
const pull = {
  number: 17, state: "open", merged: false, head: { sha: "abc" },
  user: { id: 7, login: "alice" }, base: { ref: "trunk", repo: { id: 42 } },
};

function reviewWith(...responses) {
  const requests = [];
  const review = runInNewContext(script + "\nreview", {
    opened: { number: 17 },
    async repoRead(query) {
      requests.push({ ...query });
      const response = responses.shift();
      if (response instanceof Error) throw response;
      return response;
    },
  });
  return { review, requests };
}

test("returns the diff only after finding the same open PR twice", async () => {
  const other = { ...pull, number: 18 };
  const { review, requests } = reviewWith(
    { pulls: [other, pull] }, { diff: "+fix" }, { pulls: [pull, other] },
  );
  assert.deepEqual({ ...await review() }, { headSha: "abc", author: "alice", diff: "+fix" });
  assert.deepEqual(requests, [{ view: "pulls" }, { view: "diff", pr: "17" }, { view: "pulls" }]);
});

test("skips the diff if the first list has no reviewable version", async () => {
  for (const pulls of [null, [], [{ ...pull, state: "closed" }], [{ ...pull, merged: true }]]) {
    const { review, requests } = reviewWith({ pulls });
    await assert.rejects(review(), /没有可审核版本/);
    assert.equal(requests.length, 1);
  }
});

test("discards the diff when the PR changes or leaves the first page", async () => {
  for (const change of [
    { head: { sha: "def" } }, { user: { ...pull.user, id: 8 } },
    { base: { ...pull.base, ref: "release" } }, { base: { ...pull.base, repo: { id: 43 } } },
    { state: "closed" }, { merged: true }, { number: 18 },
  ]) {
    const { review } = reviewWith({ pulls: [pull] }, { diff: "+fix" }, { pulls: [{ ...pull, ...change }] });
    await assert.rejects(review(), /版本已变化/);
  }
});

test("stops at the first failed read", async () => {
  for (const step of [0, 1, 2]) {
    const responses = [{ pulls: [pull] }, { diff: "+fix" }, { pulls: [pull] }];
    responses[step] = Error("unavailable");
    const { review, requests } = reviewWith(...responses);
    await assert.rejects(review(), /unavailable/);
    assert.equal(requests.length, step + 1);
  }
});

test("checks the reviewed SHA without caching and surfaces a stale review", async () => {
  const check = runInNewContext(script + "\ncheckMerge", {
    projectPath: "/api/v1/projects/p",
    URLSearchParams,
    async fetch(url, options) {
      assert.equal(options.cache, "no-store");
      if (url === "/api/v1/projects/p/pulls/17/merge-check?headSha=abc") {
        return { ok: true, json: async () => ({ ready: false }) };
      }
      assert.equal(url, "/api/v1/projects/p/pulls/17/merge-check?headSha=old");
      return { ok: false, json: async () => ({ error: { code: "REVIEW_STALE" } }) };
    },
  });
  assert.equal((await check(17, "abc")).ready, false);
  await assert.rejects(check(17, "old"), /REVIEW_STALE/);
});

test("recovery only reads the original PR and leaves uncertain results pending", async () => {
  const source = readFileSync(new URL("recover-merge.js", import.meta.url), "utf8");
  const pulls = [pull];
  const recover = runInNewContext(source + "\nrecoverMerge", {
    async repoRead(query) {
      assert.deepEqual({ ...query }, { view: "pulls" });
      return { pulls };
    },
  });
  assert.match(await recover(17, "abc", 7), /保留原锁/);
  pulls[0] = { ...pull, state: "closed" };
  assert.match(await recover(17, "abc", 7), /保留原锁/);
  pulls[0].merged = true;
  assert.match(await recover(17, "abc", 7), /D\.02/);
  await assert.rejects(recover(17, "old", 7), /不符/);
  await assert.rejects(recover(17, "abc", 8), /不符/);
  await assert.rejects(recover(18, "abc", 7), /未包含/);
});
