// Command merge-key derives a key from one PR after the caller has checked
// the reviewed head, author, PR number and merge commit against Gitea.
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"os"
	"strconv"

	"github.com/JeanphiloGong/contribfund/internal/contribution"
	"github.com/JeanphiloGong/contribfund/internal/integration/gitea"
)

func main() {
	repo, err := strconv.ParseInt(os.Getenv("REPO_ID"), 10, 64)
	if err != nil {
		log.Fatal("invalid REPO_ID: ", err)
	}
	var pr gitea.PullRequest
	raw, err := io.ReadAll(os.Stdin)
	if err != nil {
		log.Fatal(err)
	}
	if err := json.Unmarshal(raw, &pr); err != nil {
		log.Fatal(err)
	}
	key, err := contribution.MergeKey(repo, os.Getenv("DEFAULT_BRANCH"), contribution.Merge{
		Repo: pr.Base.Repo.ID, Author: pr.Author.ID, Merged: pr.Merged,
		Base: pr.Base.Ref, SHA: pr.MergeSHA,
	})
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("%x\n", key)
}
