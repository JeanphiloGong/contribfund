package projecthttp

import (
	"net/http"

	identityhttp "github.com/JeanphiloGong/contribfund/internal/http/identity"
)

func (h Handler) History(w http.ResponseWriter, r *http.Request) {
	user, _ := identityhttp.AuthenticatedUserFromContext(r.Context())
	rows, err := h.Pool.Query(r.Context(), `
		SELECT d.project_id::text,d.pr_number,d.head_sha,c.merge_sha,
		       d.amount::text,d.reason,d.status,d.recipient,p.contract_address,
		       pr.name || '@' || pr.gitea_owner,a.tx_hash,a.status
		FROM reward_decisions d
		JOIN contributions c USING(project_id,decision_id)
		JOIN project_contracts p USING(project_id)
		JOIN projects pr USING(project_id)
		LEFT JOIN reward_attempts a USING(decision_id)
		WHERE d.recipient_id=$1::text::bigint
		ORDER BY d.created_at DESC,d.decision_id DESC,a.created_at DESC,a.tx_hash DESC`, user.GiteaUserID)
	if err != nil {
		internal(w, err)
		return
	}
	defer rows.Close()

	items := []map[string]any{}
	for rows.Next() {
		var id, head, merge, amount, reason, status, symbol string
		var pr int64
		var recipient, contract, hash, attempt *string
		if err := rows.Scan(&id, &pr, &head, &merge, &amount, &reason, &status, &recipient, &contract, &symbol, &hash, &attempt); err != nil {
			internal(w, err)
			return
		}
		items = append(items, map[string]any{
			"projectId": id, "pr": pr, "headSha": head, "mergeSha": merge,
			"amount": amount, "reason": reason, "status": status, "recipient": recipient,
			"contract": contract, "symbol": symbol, "txHash": hash, "attempt": attempt,
		})
	}
	if err := rows.Err(); err != nil {
		internal(w, err)
		return
	}
	send(w, http.StatusOK, map[string]any{"items": items})
}
