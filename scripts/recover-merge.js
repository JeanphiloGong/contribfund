// Read the decision with recover-merge.sql first. Never retry a merge POST from this script.
// For reserving, recheck the original lock and head. For cancelling, track the cancellation.
// For merging, pass the original pr_number, head_sha and recipient_id in the project's console.
async function recoverMerge(number, headSha, authorId) {
  const { pulls } = await repoRead({ view: "pulls" });
  const pr = pulls?.find(p => p.number === number);
  if (!pr) throw Error("列表未包含该 PR，请在登记仓库中按编号核查，保留原锁");
  if (pr.head.sha !== headSha || pr.user.id !== authorId) {
    throw Error("提交或作者与原决定不符，请核查原请求和锁定记录");
  }
  if (pr.merged) return "已合并，交给 D.02 核验合并提交，不再合并或解锁";
  // An open or closed PR alone cannot prove that an earlier request will never run.
  return "结果待确认，保留原锁。核查队列和调用日志，确认原请求不可能再执行后才可按 D.01 V3 取消";
}
