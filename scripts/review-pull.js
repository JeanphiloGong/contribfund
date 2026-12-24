// B.03 V2: paste into the signed-in console with repoRead (B.01) and opened (B.02).
// Run await review() to read the current version. This does not lock the PR.
async function review() {
  const number = opened.number;
  const current = async () => {
    const { pulls } = await repoRead({ view: "pulls" });
    return pulls?.find(p => p.number === number);
  };

  const before = await current();
  if (!before?.head.sha || before.merged || before.state !== "open") {
    throw Error("当前列表中没有可审核版本");
  }

  const { diff } = await repoRead({ view: "diff", pr: String(number) });
  const after = await current();
  if (!after || after.merged || after.state !== "open" ||
      before.head.sha !== after.head.sha || before.user.id !== after.user.id ||
      before.base.repo.id !== after.base.repo.id || before.base.ref !== after.base.ref) {
    throw Error("版本已变化，请重新评审");
  }
  return { headSha: after.head.sha, author: after.user.login, diff };
}

// Call with the number and SHA from the review, even if the PR has since changed.
async function checkMerge(number, headSha) {
  const url = projectPath + "/pulls/" + number + "/merge-check?" + new URLSearchParams({ headSha });
  const response = await fetch(url, { cache: "no-store" });
  const result = await response.json();
  if (!response.ok) throw Error(result.error.code);
  return result;
}
