// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA

package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"time"

	"situlab/internal/config"
	"situlab/internal/core"
	"situlab/internal/daemon"
	"situlab/internal/forgejo"
	"situlab/internal/gitx"
	"situlab/internal/ipc"
	"situlab/internal/sftp"
	"situlab/internal/webdav"
)

// remote est le client CLI : il relaie chaque appel au DÉMON résident (qui détient la
// session et affiche la modale PIN). Connexion paresseuse — les commandes qui n'ont
// besoin de rien (version, aide) ne démarrent jamais le démon.
type remote struct {
	cl   *ipc.Client
	last time.Time // dernier échange
}

// staleAfter : au-delà, la connexion est rouverte avant usage. Le démon coupe une connexion muette 5 minutes.
const staleAfter = 4 * time.Minute

// drop oublie une connexion perdue ou trop ancienne : l'appel suivant en ouvre une autre.
func (r *remote) drop() {
	if r.cl != nil {
		_ = r.cl.Close()
		r.cl = nil
	}
}

func newRemote() *remote { return &remote{} }

// clientActor : surface de l'appelant, jointe à chaque requête démon pour le journal local. « cli »
// par défaut ; runMCP la bascule sur « mcp » (processus distinct, donc var process-globale correcte).
var clientActor = "cli"

// ensure garantit une connexion au démon ; s'il est absent, le démarre puis réessaie.
func (r *remote) ensure() error {
	if r.cl != nil && !r.last.IsZero() && time.Since(r.last) > staleAfter {
		r.drop()
	}
	r.last = time.Now()
	if r.cl != nil {
		return nil
	}
	path := ipc.SocketPath()
	if cl, err := ipc.Dial(path); err == nil {
		r.cl = cl
		return nil
	}
	if err := launch(); err != nil {
		return err
	}
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		time.Sleep(150 * time.Millisecond)
		if cl, err := ipc.Dial(path); err == nil {
			r.cl = cl
			return nil
		}
	}
	return errors.New("impossible de joindre le démon SituLab (il ne répond pas)")
}

// launch démarre SituLab. Les tests le neutralisent : leur propre exécutable se relancerait sans fin.
var launch = startDaemon

// startDaemon lance le binaire SituLab sans argument : il ouvre la fenêtre ET démarre le
// démon (serveur IPC). Process détaché : la CLI n'attend pas.
func startDaemon() error {
	exe, err := config.SelfExe()
	if err != nil {
		return err
	}
	cmd := exec.Command(exe)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = nil, nil, nil
	return cmd.Start()
}

// kindError porte le classement d'erreur du démon pour retrouver les codes de sortie.
type kindError struct {
	msg  string
	kind string
}

func (e kindError) Error() string { return e.msg }
func (e kindError) Is(target error) bool {
	switch e.kind {
	case "noinstance":
		return target == core.ErrNoInstance
	case "pinneeded":
		return target == core.ErrPINNeeded
	case "pinlocked":
		return target == core.ErrPINLocked
	case "nogit":
		return target == core.ErrNoGit
	case "locked":
		return target == core.ErrLocked
	case "pintimeout":
		return target == core.ErrPINTimeout
	}
	return false
}

// call envoie une opération au démon et décode éventuellement le résultat dans out.
func (r *remote) call(op string, a daemon.Args, out any) error {
	if err := r.ensure(); err != nil {
		return err
	}
	// Réactivité agent : une mutation peut ouvrir la fenêtre PIN sur le poste et faire ATTENDRE l'appel.
	// On signale TOUT DE SUITE (avant de bloquer) que l'agent attend un geste humain, avec le délai MAX
	// (source unique core.PINPromptTTL) : il sait combien de temps patienter, puis — à l'expiration —
	// relancer. En mode texte : une phrase lisible. En --output json : un objet sur stderr (stdout reste
	// propre), parsable, pour une boucle d'agent nette (besoin #6). L'issue réelle (confirmé/refusé/
	// expiré) reste portée par le code de sortie et le type d'erreur.
	if daemon.IsWriteOp(op) {
		if flagOutput == "json" {
			fmt.Fprintf(os.Stderr, "{\"situlab_pin_pending\":true,\"max_wait_sec\":%d}\n", core.PINPromptTTLSeconds())
		} else {
			fmt.Fprintf(os.Stderr, "⏳ Action sensible : si un PIN est requis, validez la fenêtre SituLab sur le poste (max %d s)…\n", core.PINPromptTTLSeconds())
		}
	}
	// Point 4 : l'agent peut joindre son « pourquoi » (--intent) ; la fenêtre PIN le montre, distinct
	// des actions que SituLab constate. Pur affichage, n'autorise rien.
	if a.Intent == "" {
		a.Intent = flagIntent
	}
	raw, _ := json.Marshal(a)
	resp, err := r.cl.Call(ipc.Request{Op: op, Args: raw, Actor: clientActor})
	if err != nil {
		r.drop() // la fenêtre qui servait s'est fermée : une autre a pu prendre le relais
		return err
	}
	r.last = time.Now()
	if !resp.OK {
		return kindError{msg: resp.Err, kind: resp.Kind}
	}
	if out != nil && len(resp.Data) > 0 && string(resp.Data) != "null" {
		return json.Unmarshal(resp.Data, out)
	}
	return nil
}

// callStr décode un retour { "<key>": "<valeur>" }.
func (r *remote) callStr(op, key string, a daemon.Args) (string, error) {
	var m map[string]string
	if err := r.call(op, a, &m); err != nil {
		return "", err
	}
	return m[key], nil
}

// --- surface appelée par cli.go (mêmes signatures que *core.Service) ---

func (r *remote) Doctor() (core.Doctor, error) {
	var d core.Doctor
	err := r.call(daemon.OpDoctor, daemon.Args{}, &d)
	return d, err
}

func (r *remote) PINSet() (bool, error) {
	var s daemon.Status
	err := r.call(daemon.OpStatus, daemon.Args{}, &s)
	return s.PINSet, err
}

func (r *remote) Unlock() error {
	// Pas de PIN sur le socket : le démon ouvre la fenêtre de saisie sur le poste.
	return r.call(daemon.OpUnlock, daemon.Args{}, nil)
}

func (r *remote) Lock() error {
	return r.call(daemon.OpLock, daemon.Args{}, nil)
}

func (r *remote) Status() (daemon.Status, error) {
	var s daemon.Status
	return s, r.call(daemon.OpStatus, daemon.Args{}, &s)
}

func (r *remote) Instances() ([]config.Instance, error) {
	var v []config.Instance
	err := r.call(daemon.OpInstanceList, daemon.Args{}, &v)
	return v, err
}

func (r *remote) AddInstanceToken(name, provider, url, token string) error {
	return r.call(daemon.OpInstanceAdd, daemon.Args{Name: name, Provider: provider, URL: url, Token: token}, nil)
}

func (r *remote) AddInstanceLogin(name, url, user, password, otp string, adminScope, remember bool) error {
	return r.call(daemon.OpInstanceLogin, daemon.Args{Name: name, URL: url, User: user, Password: password, OTP: otp, AdminScope: adminScope, Remember: remember}, nil)
}

func (r *remote) RemoveInstance(name string) error {
	return r.call(daemon.OpInstanceRm, daemon.Args{Name: name}, nil)
}

func (r *remote) SetDefaultInstance(name string) error {
	return r.call(daemon.OpInstanceDef, daemon.Args{Name: name}, nil)
}

func (r *remote) TestInstance(name string) (*forgejo.User, error) {
	var u forgejo.User
	if err := r.call(daemon.OpInstanceTest, daemon.Args{Instance: name}, &u); err != nil {
		return nil, err
	}
	return &u, nil
}

func (r *remote) Whoami(instance string) (*forgejo.User, error) {
	var u forgejo.User
	if err := r.call(daemon.OpWhoami, daemon.Args{Instance: instance}, &u); err != nil {
		return nil, err
	}
	return &u, nil
}

func (r *remote) Dashboard(instance string) (*core.DashboardData, error) {
	var d core.DashboardData
	if err := r.call(daemon.OpDashboard, daemon.Args{Instance: instance}, &d); err != nil {
		return nil, err
	}
	return &d, nil
}

func (r *remote) Repos(instance string) ([]forgejo.Repo, error) {
	var v []forgejo.Repo
	return v, r.call(daemon.OpRepoList, daemon.Args{Instance: instance}, &v)
}

func (r *remote) ViewRepo(instance, owner, repo string) (*forgejo.Repo, error) {
	var x forgejo.Repo
	if err := r.call(daemon.OpRepoView, daemon.Args{Instance: instance, Owner: owner, Repo: repo}, &x); err != nil {
		return nil, err
	}
	return &x, nil
}

func (r *remote) RepoBranches(instance, owner, repo string) ([]forgejo.Branch, error) {
	var v []forgejo.Branch
	return v, r.call(daemon.OpRepoBranches, daemon.Args{Instance: instance, Owner: owner, Repo: repo}, &v)
}

func (r *remote) RepoTags(instance, owner, repo string) ([]forgejo.Tag, error) {
	var v []forgejo.Tag
	return v, r.call(daemon.OpRepoTags, daemon.Args{Instance: instance, Owner: owner, Repo: repo}, &v)
}

func (r *remote) RepoCommits(instance, owner, repo, ref string, limit int) ([]forgejo.Commit, error) {
	var v []forgejo.Commit
	return v, r.call(daemon.OpRepoCommits, daemon.Args{Instance: instance, Owner: owner, Repo: repo, Ref: ref, Limit: limit}, &v)
}

func (r *remote) RepoContents(instance, owner, repo, path, ref string) ([]forgejo.Entry, error) {
	var v []forgejo.Entry
	return v, r.call(daemon.OpRepoTree, daemon.Args{Instance: instance, Owner: owner, Repo: repo, Path: path, Ref: ref}, &v)
}

func (r *remote) RepoFile(instance, owner, repo, path, ref string) (string, error) {
	return r.callStr(daemon.OpRepoFile, "content", daemon.Args{Instance: instance, Owner: owner, Repo: repo, Path: path, Ref: ref})
}

func (r *remote) SetRepoDescription(instance, owner, repo, desc string) error {
	return r.call(daemon.OpRepoSetDesc, daemon.Args{Instance: instance, Owner: owner, Repo: repo, Desc: desc}, nil)
}

func (r *remote) Orgs(instance string) ([]forgejo.Org, error) {
	var v []forgejo.Org
	return v, r.call(daemon.OpOrgList, daemon.Args{Instance: instance}, &v)
}

// Tokens liste les jetons via une AUTH BASIQUE (user+mot de passe +2FA) — Forgejo n'autorise pas la
// gestion des jetons par jeton, seulement par identifiants (comme create/delete).
func (r *remote) Tokens(instance, user, password, otp string) ([]forgejo.Token, error) {
	var v []forgejo.Token
	return v, r.call(daemon.OpTokensList, daemon.Args{Instance: instance, User: user, Password: password, OTP: otp}, &v)
}

func (r *remote) Clone(instance, owner, repo, dir string) (string, error) {
	return r.callStr(daemon.OpClone, "output", daemon.Args{Instance: instance, Owner: owner, Repo: repo, Dir: dir})
}

func (r *remote) Push(instance, path string) (string, error) {
	return r.callStr(daemon.OpPush, "output", daemon.Args{Instance: instance, Path: path})
}

func (r *remote) Synchronize(instance, path, message string) (*core.SyncResult, error) {
	var x core.SyncResult
	if err := r.call(daemon.OpSync, daemon.Args{Instance: instance, Path: path, Message: message}, &x); err != nil {
		return nil, err
	}
	return &x, nil
}

func (r *remote) Fetch(instance, path string) (string, error) {
	return r.callStr(daemon.OpFetch, "output", daemon.Args{Instance: instance, Path: path})
}

func (r *remote) Pull(instance, path string) (string, error) {
	return r.callStr(daemon.OpPull, "output", daemon.Args{Instance: instance, Path: path})
}

func (r *remote) Diff(path string) (string, error) {
	return r.callStr(daemon.OpDiff, "output", daemon.Args{Path: path})
}

func (r *remote) Commit(path, message string) (string, error) {
	return r.callStr(daemon.OpCommit, "output", daemon.Args{Path: path, Message: message})
}

func (r *remote) CreateRepo(instance, owner, name, desc string, private bool) (*forgejo.Repo, error) {
	var x forgejo.Repo
	if err := r.call(daemon.OpRepoCreate, daemon.Args{Instance: instance, Owner: owner, Name: name, Desc: desc, Private: private}, &x); err != nil {
		return nil, err
	}
	return &x, nil
}

func (r *remote) DeleteRepo(instance, owner, repo string) error {
	return r.call(daemon.OpRepoDelete, daemon.Args{Instance: instance, Owner: owner, Repo: repo}, nil)
}

func (r *remote) CreateIssue(instance, owner, repo, title, body string) (*forgejo.Issue, error) {
	var x forgejo.Issue
	if err := r.call(daemon.OpIssueCreate, daemon.Args{Instance: instance, Owner: owner, Repo: repo, Title: title, Body: body}, &x); err != nil {
		return nil, err
	}
	return &x, nil
}

func (r *remote) RepoIssues(instance, owner, repo, state string) ([]forgejo.Issue, error) {
	var v []forgejo.Issue
	return v, r.call(daemon.OpIssueList, daemon.Args{Instance: instance, Owner: owner, Repo: repo, State: state}, &v)
}

func (r *remote) RepoPulls(instance, owner, repo, state string) ([]forgejo.Issue, error) {
	var v []forgejo.Issue
	return v, r.call(daemon.OpPullList, daemon.Args{Instance: instance, Owner: owner, Repo: repo, State: state}, &v)
}

func (r *remote) CommentIssue(instance, owner, repo string, index int, body string) error {
	return r.call(daemon.OpIssueComment, daemon.Args{Instance: instance, Owner: owner, Repo: repo, Index: index, Body: body}, nil)
}

func (r *remote) SetIssueState(instance, owner, repo string, index int, state string) error {
	return r.call(daemon.OpIssueState, daemon.Args{Instance: instance, Owner: owner, Repo: repo, Index: index, State: state}, nil)
}

func (r *remote) EditIssue(instance, owner, repo string, index int, title, body string) error {
	return r.call(daemon.OpIssueEdit, daemon.Args{Instance: instance, Owner: owner, Repo: repo, Index: index, Title: title, Body: body}, nil)
}

func (r *remote) CreatePull(instance, owner, repo, title, head, base, body string) (*forgejo.Issue, error) {
	var x forgejo.Issue
	if err := r.call(daemon.OpPullCreate, daemon.Args{Instance: instance, Owner: owner, Repo: repo, Title: title, Head: head, Base: base, Body: body}, &x); err != nil {
		return nil, err
	}
	return &x, nil
}

func (r *remote) MergePull(instance, owner, repo string, index int, method string) error {
	return r.call(daemon.OpPullMerge, daemon.Args{Instance: instance, Owner: owner, Repo: repo, Index: index, Method: method}, nil)
}

func (r *remote) AdminUsers(instance string) ([]forgejo.AdminUser, error) {
	var v []forgejo.AdminUser
	return v, r.call(daemon.OpAdminUsers, daemon.Args{Instance: instance}, &v)
}

func (r *remote) ConsolidatedDirectory() (*core.Directory, error) {
	var x core.Directory
	if err := r.call(daemon.OpDirectory, daemon.Args{}, &x); err != nil {
		return nil, err
	}
	return &x, nil
}

func (r *remote) AdminCreateUser(instance, username, email, password string, admin bool) (*forgejo.AdminUser, error) {
	var x forgejo.AdminUser
	if err := r.call(daemon.OpAdminUserNew, daemon.Args{Instance: instance, Name: username, Email: email, Password: password, Admin: admin}, &x); err != nil {
		return nil, err
	}
	return &x, nil
}

func (r *remote) TokenCreate(instance, user, password, otp, name string, scopes, repos []string) (string, error) {
	return r.callStr(daemon.OpTokenMgrNew, "token", daemon.Args{Instance: instance, User: user, Password: password, OTP: otp, Name: name, Scopes: scopes, Repos: repos})
}

func (r *remote) TokenDelete(instance, user, password, otp string, id int64) error {
	return r.call(daemon.OpTokenMgrDel, daemon.Args{Instance: instance, User: user, Password: password, OTP: otp, ID: id}, nil)
}

func (r *remote) LocalRepos() ([]*gitx.Status, error) {
	var v []*gitx.Status
	return v, r.call(daemon.OpLocalList, daemon.Args{}, &v)
}

func (r *remote) LocalStatus(path string) (*gitx.Status, error) {
	var x gitx.Status
	if err := r.call(daemon.OpLocalStatus, daemon.Args{Path: path}, &x); err != nil {
		return nil, err
	}
	return &x, nil
}

func (r *remote) AddLocalRepo(path string) error {
	return r.call(daemon.OpLocalAdd, daemon.Args{Path: path}, nil)
}

func (r *remote) RemoveLocalRepo(path string) error {
	return r.call(daemon.OpLocalRemove, daemon.Args{Path: path}, nil)
}

// --- v1.2 : PR (détail/diff/fichiers/revue/état/édition), releases/tags, réglages dépôt, labels/assignés/milestones ---

func (r *remote) PullDetail(instance, owner, repo string, index int) (*forgejo.PullInfo, error) {
	var x forgejo.PullInfo
	if err := r.call(daemon.OpPullDetail, daemon.Args{Instance: instance, Owner: owner, Repo: repo, Index: index}, &x); err != nil {
		return nil, err
	}
	return &x, nil
}

func (r *remote) PullDiff(instance, owner, repo string, index int) (string, error) {
	return r.callStr(daemon.OpPullDiff, "diff", daemon.Args{Instance: instance, Owner: owner, Repo: repo, Index: index})
}

func (r *remote) PullFiles(instance, owner, repo string, index int) ([]forgejo.PullFile, error) {
	var v []forgejo.PullFile
	return v, r.call(daemon.OpPullFiles, daemon.Args{Instance: instance, Owner: owner, Repo: repo, Index: index}, &v)
}

func (r *remote) ReviewPull(instance, owner, repo string, index int, event, body string) error {
	return r.call(daemon.OpPullReview, daemon.Args{Instance: instance, Owner: owner, Repo: repo, Index: index, Event: event, Body: body}, nil)
}

func (r *remote) SetPullState(instance, owner, repo string, index int, state string) error {
	return r.call(daemon.OpPullState, daemon.Args{Instance: instance, Owner: owner, Repo: repo, Index: index, State: state}, nil)
}

func (r *remote) EditPull(instance, owner, repo string, index int, title, body string) error {
	return r.call(daemon.OpPullEdit, daemon.Args{Instance: instance, Owner: owner, Repo: repo, Index: index, Title: title, Body: body}, nil)
}

func (r *remote) CreateRelease(instance, owner, repo, tag, name, body, target string, draft, prerelease bool) (*forgejo.Release, error) {
	var x forgejo.Release
	if err := r.call(daemon.OpReleaseNew, daemon.Args{Instance: instance, Owner: owner, Repo: repo, Tag: tag, Name: name, Body: body, Target: target, Draft: draft, Prerelease: prerelease}, &x); err != nil {
		return nil, err
	}
	return &x, nil
}

func (r *remote) RepoReleases(instance, owner, repo string) ([]forgejo.Release, error) {
	var v []forgejo.Release
	return v, r.call(daemon.OpReleaseList, daemon.Args{Instance: instance, Owner: owner, Repo: repo}, &v)
}

func (r *remote) DeleteRelease(instance, owner, repo string, id int64) error {
	return r.call(daemon.OpReleaseDel, daemon.Args{Instance: instance, Owner: owner, Repo: repo, ID: id}, nil)
}

func (r *remote) CreateTag(instance, owner, repo, tag, target string) error {
	return r.call(daemon.OpTagNew, daemon.Args{Instance: instance, Owner: owner, Repo: repo, Tag: tag, Target: target}, nil)
}

func (r *remote) DeleteTag(instance, owner, repo, tag string) error {
	return r.call(daemon.OpTagDel, daemon.Args{Instance: instance, Owner: owner, Repo: repo, Tag: tag}, nil)
}

func (r *remote) DeleteRemoteBranch(instance, owner, repo, branch string) error {
	return r.call(daemon.OpRepoDelBranch, daemon.Args{Instance: instance, Owner: owner, Repo: repo, Branch: branch}, nil)
}

func (r *remote) RenameRepo(instance, owner, repo, newName string) (*forgejo.Repo, error) {
	var x forgejo.Repo
	if err := r.call(daemon.OpRepoRename, daemon.Args{Instance: instance, Owner: owner, Repo: repo, Name: newName}, &x); err != nil {
		return nil, err
	}
	return &x, nil
}

func (r *remote) SetRepoVisibility(instance, owner, repo string, private bool) (*forgejo.Repo, error) {
	var x forgejo.Repo
	if err := r.call(daemon.OpRepoVis, daemon.Args{Instance: instance, Owner: owner, Repo: repo, Private: private}, &x); err != nil {
		return nil, err
	}
	return &x, nil
}

func (r *remote) ArchiveRepo(instance, owner, repo string, archived bool) (*forgejo.Repo, error) {
	var x forgejo.Repo
	if err := r.call(daemon.OpRepoArchive, daemon.Args{Instance: instance, Owner: owner, Repo: repo, Archived: archived}, &x); err != nil {
		return nil, err
	}
	return &x, nil
}

func (r *remote) SetDefaultBranch(instance, owner, repo, branch string) (*forgejo.Repo, error) {
	var x forgejo.Repo
	if err := r.call(daemon.OpRepoDefBranch, daemon.Args{Instance: instance, Owner: owner, Repo: repo, Branch: branch}, &x); err != nil {
		return nil, err
	}
	return &x, nil
}

func (r *remote) RepoLabels(instance, owner, repo string) ([]forgejo.Label, error) {
	var v []forgejo.Label
	return v, r.call(daemon.OpLabelList, daemon.Args{Instance: instance, Owner: owner, Repo: repo}, &v)
}

func (r *remote) RepoMilestones(instance, owner, repo string) ([]forgejo.Milestone, error) {
	var v []forgejo.Milestone
	return v, r.call(daemon.OpMilestoneList, daemon.Args{Instance: instance, Owner: owner, Repo: repo}, &v)
}

func (r *remote) SetIssueLabels(instance, owner, repo string, index int, labels []string) error {
	return r.call(daemon.OpIssueLabels, daemon.Args{Instance: instance, Owner: owner, Repo: repo, Index: index, Labels: labels}, nil)
}

func (r *remote) SetIssueAssignees(instance, owner, repo string, index int, assignees []string) error {
	return r.call(daemon.OpIssueAssign, daemon.Args{Instance: instance, Owner: owner, Repo: repo, Index: index, Assignees: assignees}, nil)
}

func (r *remote) SetIssueMilestone(instance, owner, repo string, index int, milestoneID int64) error {
	return r.call(daemon.OpIssueMilestn, daemon.Args{Instance: instance, Owner: owner, Repo: repo, Index: index, MilestoneID: milestoneID}, nil)
}

// --- Git local (workflow dev) : branches, restore, log, stash (sans PIN) ---

func (r *remote) GitCreateBranch(path, name string) (string, error) {
	return r.callStr(daemon.OpGitBranchNew, "output", daemon.Args{Path: path, Name: name})
}
func (r *remote) GitSwitchBranch(path, name string) (string, error) {
	return r.callStr(daemon.OpGitSwitch, "output", daemon.Args{Path: path, Name: name})
}
func (r *remote) GitDeleteBranch(path, name string, force bool) (string, error) {
	return r.callStr(daemon.OpGitBranchDel, "output", daemon.Args{Path: path, Name: name, Force: force})
}
func (r *remote) GitWorktrees(path string) ([]gitx.Worktree, error) {
	var v []gitx.Worktree
	return v, r.call(daemon.OpGitWorktreeList, daemon.Args{Path: path}, &v)
}
func (r *remote) GitWorktreeAdd(path, wtPath, branch string, createBranch bool) (string, error) {
	return r.callStr(daemon.OpGitWorktreeAdd, "output", daemon.Args{Path: path, Dir: wtPath, Name: branch, Create: createBranch})
}
func (r *remote) GitWorktreeRemove(path, wtPath string, force bool) (string, error) {
	return r.callStr(daemon.OpGitWorktreeRm, "output", daemon.Args{Path: path, Dir: wtPath, Force: force})
}
func (r *remote) GitWorktreePrune(path string) (string, error) {
	return r.callStr(daemon.OpGitWorktreePrn, "output", daemon.Args{Path: path})
}
func (r *remote) GitDiscard(path, file string) (string, error) {
	return r.callStr(daemon.OpGitDiscard, "output", daemon.Args{Path: path, File: file})
}
func (r *remote) GitLog(path string, limit int) ([]gitx.LocalCommit, error) {
	var v []gitx.LocalCommit
	return v, r.call(daemon.OpGitLog, daemon.Args{Path: path, Limit: limit}, &v)
}
func (r *remote) AttestHistory(path string, limit int) ([]core.AttestedCommit, error) {
	var v []core.AttestedCommit
	return v, r.call(daemon.OpAttestStatus, daemon.Args{Path: path, Limit: limit}, &v)
}
func (r *remote) GenerateSignKey(instance string) (string, error) {
	return r.callStr(daemon.OpAttestGenKey, "public_key", daemon.Args{Instance: instance})
}
func (r *remote) InstallSignCert(instance, certJSON string) error {
	return r.call(daemon.OpAttestCert, daemon.Args{Instance: instance, Body: certJSON}, nil)
}
func (r *remote) GitStashSave(path, message string) (string, error) {
	return r.callStr(daemon.OpGitStashSave, "output", daemon.Args{Path: path, Message: message})
}
func (r *remote) GitStashList(path string) (string, error) {
	return r.callStr(daemon.OpGitStashList, "output", daemon.Args{Path: path})
}
func (r *remote) GitStashPop(path string) (string, error) {
	return r.callStr(daemon.OpGitStashPop, "output", daemon.Args{Path: path})
}

// --- Git « complet » (v1.6) : merge/rebase/cherry-pick/revert/reset/amend/staging/tag + push réécrit ---

func (r *remote) GitMerge(path, ref string) (string, error) {
	return r.callStr(daemon.OpGitMerge, "output", daemon.Args{Path: path, Ref: ref})
}
func (r *remote) GitMergeAbort(path string) (string, error) {
	return r.callStr(daemon.OpGitMergeAbort, "output", daemon.Args{Path: path})
}
func (r *remote) GitRebase(path, upstream string) (string, error) {
	return r.callStr(daemon.OpGitRebase, "output", daemon.Args{Path: path, Ref: upstream})
}
func (r *remote) GitRebaseContinue(path string) (string, error) {
	return r.callStr(daemon.OpGitRebaseCont, "output", daemon.Args{Path: path})
}
func (r *remote) GitRebaseAbort(path string) (string, error) {
	return r.callStr(daemon.OpGitRebaseAbort, "output", daemon.Args{Path: path})
}
func (r *remote) GitCherryPick(path, commit string) (string, error) {
	return r.callStr(daemon.OpGitCherryPick, "output", daemon.Args{Path: path, Ref: commit})
}
func (r *remote) GitCherryPickContinue(path string) (string, error) {
	return r.callStr(daemon.OpGitCherryCont, "output", daemon.Args{Path: path})
}
func (r *remote) GitCherryPickAbort(path string) (string, error) {
	return r.callStr(daemon.OpGitCherryAbort, "output", daemon.Args{Path: path})
}
func (r *remote) GitRevert(path, commit string) (string, error) {
	return r.callStr(daemon.OpGitRevert, "output", daemon.Args{Path: path, Ref: commit})
}
func (r *remote) GitReset(path, mode, ref string) (string, error) {
	return r.callStr(daemon.OpGitReset, "output", daemon.Args{Path: path, Method: mode, Ref: ref})
}
func (r *remote) GitAmend(path, message string) (string, error) {
	return r.callStr(daemon.OpGitAmend, "output", daemon.Args{Path: path, Message: message})
}
func (r *remote) GitCommitPaths(path, message string, paths []string) (string, error) {
	return r.callStr(daemon.OpGitCommitPaths, "output", daemon.Args{Path: path, Message: message, Paths: paths})
}
func (r *remote) GitTagCreate(path, name, message string) (string, error) {
	return r.callStr(daemon.OpGitTagCreate, "output", daemon.Args{Path: path, Tag: name, Message: message})
}
func (r *remote) GitPushForce(instance, path string) (string, error) {
	return r.callStr(daemon.OpGitPushForce, "output", daemon.Args{Instance: instance, Path: path})
}
func (r *remote) GitPushTag(instance, path, tag string) (string, error) {
	return r.callStr(daemon.OpGitPushTag, "output", daemon.Args{Instance: instance, Path: path, Tag: tag})
}

// --- Projets atelier↔production (v1.7.1) : lecture ---

func (r *remote) ProjectsLight() ([]core.ProjectLightView, error) {
	var v []core.ProjectLightView
	return v, r.call(daemon.OpProjectLight, daemon.Args{}, &v)
}

func (r *remote) Projects() ([]config.Project, error) {
	var v []config.Project
	return v, r.call(daemon.OpProjectList, daemon.Args{}, &v)
}
func (r *remote) ProjectStatus(name string) (*core.ProjectView, error) {
	var x core.ProjectView
	if err := r.call(daemon.OpProjectStatus, daemon.Args{Name: name}, &x); err != nil {
		return nil, err
	}
	return &x, nil
}
func (r *remote) ProjectPromote(name string, prodIndex int, sourceBranch, version, targetBranch, mode, notes string) (*core.PromoteResult, error) {
	var x core.PromoteResult
	if err := r.call(daemon.OpProjectPromote, daemon.Args{Name: name, Index: prodIndex, Head: sourceBranch, Tag: version, Base: targetBranch, Mode: mode, Body: notes}, &x); err != nil {
		return nil, err
	}
	return &x, nil
}

// --- Clouds de fichiers souverains (CORPUS, v1.10) ---

func (r *remote) FileClouds() ([]config.FileCloud, error) {
	var x []config.FileCloud
	err := r.call(daemon.OpCloudConns, daemon.Args{}, &x)
	return x, err
}

func (r *remote) CloudAllowedDirs(cloud string) ([]string, error) {
	var m map[string][]string
	if err := r.call(daemon.OpCloudAllowed, daemon.Args{Cloud: cloud}, &m); err != nil {
		return nil, err
	}
	return m["dirs"], nil
}

func (r *remote) AddFileCloud(name, kind, url, user, password string) error {
	return r.call(daemon.OpCloudAdd, daemon.Args{Name: name, Provider: kind, URL: url, User: user, Password: password}, nil)
}

func (r *remote) RemoveFileCloud(name string) error {
	return r.call(daemon.OpCloudRemove, daemon.Args{Name: name}, nil)
}

func (r *remote) SetDefaultCloud(name string) error {
	return r.call(daemon.OpCloudDef, daemon.Args{Name: name}, nil)
}

func (r *remote) CloudList(cloud, dir string) ([]webdav.Entry, error) {
	var x []webdav.Entry
	err := r.call(daemon.OpCloudList, daemon.Args{Cloud: cloud, Path: dir}, &x)
	return x, err
}

func (r *remote) CloudDownload(cloud, remotePath, localDest string) error {
	return r.call(daemon.OpCloudGet, daemon.Args{Cloud: cloud, Path: remotePath, Local: localDest}, nil)
}

func (r *remote) CloudRead(cloud, path string) (string, error) {
	return r.callStr(daemon.OpCloudRead, "content", daemon.Args{Cloud: cloud, Path: path})
}

func (r *remote) CloudMkdir(cloud, path string) error {
	return r.call(daemon.OpCloudMkdir, daemon.Args{Cloud: cloud, Path: path}, nil)
}

func (r *remote) CloudUpload(cloud, localPath, remoteDir string) error {
	return r.call(daemon.OpCloudUpload, daemon.Args{Cloud: cloud, Local: localPath, Path: remoteDir}, nil)
}

func (r *remote) CloudWrite(cloud, remotePath, content string) error {
	return r.call(daemon.OpCloudWrite, daemon.Args{Cloud: cloud, Path: remotePath, Content: content}, nil)
}

func (r *remote) CloudDelete(cloud, path string) error {
	return r.call(daemon.OpCloudDelete, daemon.Args{Cloud: cloud, Path: path}, nil)
}

// CloudPolicy renvoie les niveaux de droits résolus (write/delete/rights) pour un chemin — lecture,
// pour que l'agent connaisse ses limites avant d'agir (v1.18.2).
func (r *remote) CloudPolicy(cloud, path string) (map[string]string, error) {
	var m map[string]string
	err := r.call(daemon.OpCloudPolicy, daemon.Args{Cloud: cloud, Path: path}, &m)
	return m, err
}

// --- Dépôts SFTP (v1.22) ---

func (r *remote) SFTPConns() ([]config.SFTPConn, error) {
	var x []config.SFTPConn
	err := r.call(daemon.OpSFTPList, daemon.Args{}, &x)
	return x, err
}

func (r *remote) AddSFTP(name, host string, port int, user, auth, rootDir, secret, passphrase string) error {
	return r.call(daemon.OpSFTPAdd, daemon.Args{Name: name, Host: host, Port: port, User: user, Auth: auth, RootDir: rootDir, Password: secret, Passphrase: passphrase}, nil)
}

func (r *remote) RemoveSFTP(name string) error {
	return r.call(daemon.OpSFTPRemove, daemon.Args{Name: name}, nil)
}

func (r *remote) SetDefaultSFTP(name string) error {
	return r.call(daemon.OpSFTPDefault, daemon.Args{Name: name}, nil)
}

func (r *remote) SFTPList(conn, dir string) ([]sftp.Entry, error) {
	var x []sftp.Entry
	err := r.call(daemon.OpSFTPLs, daemon.Args{SFTP: conn, Path: dir}, &x)
	return x, err
}

func (r *remote) SFTPPlan(conn, remoteDir, srcKind, srcPath, srcRef, onExist string) (*core.SFTPDepositReport, error) {
	var rep core.SFTPDepositReport
	err := r.call(daemon.OpSFTPPlan, daemon.Args{SFTP: conn, RemoteDir: remoteDir, SrcKind: srcKind, SrcPath: srcPath, SrcRef: srcRef, OnExist: onExist}, &rep)
	return &rep, err
}

func (r *remote) SFTPDeposit(conn, remoteDir, srcKind, srcPath, srcRef, onExist string) (*core.SFTPDepositReport, error) {
	var rep core.SFTPDepositReport
	err := r.call(daemon.OpSFTPDeposit, daemon.Args{SFTP: conn, RemoteDir: remoteDir, SrcKind: srcKind, SrcPath: srcPath, SrcRef: srcRef, OnExist: onExist}, &rep)
	return &rep, err
}

func (r *remote) SFTPPlanVersion(conn, slug, ref string) (*core.SFTPVersionResult, error) {
	var res core.SFTPVersionResult
	err := r.call(daemon.OpSFTPVersionPlan, daemon.Args{SFTP: conn, Slug: slug, SrcRef: ref}, &res)
	return &res, err
}

func (r *remote) SFTPPublishVersion(conn, slug, ref string) (*core.SFTPVersionResult, error) {
	var res core.SFTPVersionResult
	err := r.call(daemon.OpSFTPVersion, daemon.Args{SFTP: conn, Slug: slug, SrcRef: ref}, &res)
	return &res, err
}

func (r *remote) SFTPVersions(conn, slug string) (*core.SFTPVersionIndex, error) {
	var idx core.SFTPVersionIndex
	err := r.call(daemon.OpSFTPVersions, daemon.Args{SFTP: conn, Slug: slug}, &idx)
	return &idx, err
}

func (r *remote) SFTPDiffusionDigest(conn string) (*core.SFTPDiffusionDigest, error) {
	var d core.SFTPDiffusionDigest
	err := r.call(daemon.OpSFTPDiffusionDigest, daemon.Args{SFTP: conn}, &d)
	return &d, err
}

func (r *remote) SFTPDiffusionProject(conn, slug string) (*core.SFTPDiffusion, error) {
	var d core.SFTPDiffusion
	err := r.call(daemon.OpSFTPDiffusionProject, daemon.Args{SFTP: conn, Slug: slug}, &d)
	return &d, err
}

func (r *remote) SFTPSetDiffusion(conn, slug string, cfg core.SFTPDiffusionConfig) (*core.SFTPDiffusion, error) {
	var d core.SFTPDiffusion
	err := r.call(daemon.OpSFTPDiffusionSet, daemon.Args{
		SFTP: conn, Slug: slug, Domain: cfg.Domain, Host: cfg.Host, Port: cfg.Port,
		SFTPUser: cfg.User, Auth: cfg.Auth, Secret: cfg.Secret, Passphrase: cfg.Passphrase, RemotePath: cfg.RemotePath,
	}, &d)
	return &d, err
}

func (r *remote) SFTPPublishDiffusion(conn, slug, ref, by string) (*core.DiffusionPublishResult, error) {
	var d core.DiffusionPublishResult
	err := r.call(daemon.OpSFTPDiffusionPublish, daemon.Args{SFTP: conn, Slug: slug, SrcRef: ref, By: by}, &d)
	return &d, err
}

func (r *remote) SFTPGitMapping(conn string) (*core.SFTPMapping, error) {
	var m core.SFTPMapping
	err := r.call(daemon.OpSFTPMapping, daemon.Args{SFTP: conn}, &m)
	return &m, err
}

func (r *remote) SFTPGitLinks() ([]core.SFTPGitLink, error) {
	var x []core.SFTPGitLink
	err := r.call(daemon.OpSFTPLinks, daemon.Args{}, &x)
	return x, err
}

// --- Retours clients de maquette (1.22.16) ---

func (r *remote) RetoursDigest(conn string) (*core.RetoursDigest, error) {
	var d core.RetoursDigest
	err := r.call(daemon.OpRetoursDigest, daemon.Args{SFTP: conn}, &d)
	return &d, err
}

func (r *remote) RetoursThreads(conn, slug, status, since string) (*core.RetoursThreads, error) {
	var t core.RetoursThreads
	err := r.call(daemon.OpRetoursList, daemon.Args{SFTP: conn, Slug: slug, State: status, Since: since}, &t)
	return &t, err
}

func (r *remote) RetourThread(conn, id string) (*core.RetourThread, error) {
	var t core.RetourThread
	err := r.call(daemon.OpRetoursThread, daemon.Args{SFTP: conn, Thread: id}, &t)
	return &t, err
}

func (r *remote) RetoursBadge() (*core.RetoursBadge, error) {
	var b core.RetoursBadge
	err := r.call(daemon.OpRetoursBadge, daemon.Args{}, &b)
	return &b, err
}

func (r *remote) WebDAVChain(conn, slug string) (*core.WebDAVChain, error) {
	var c core.WebDAVChain
	err := r.call(daemon.OpRetoursChain, daemon.Args{SFTP: conn, Slug: slug}, &c)
	return &c, err
}

func (r *remote) RetourSetStatus(conn, id, status, author string) (*core.RetourThread, error) {
	var t core.RetourThread
	err := r.call(daemon.OpRetoursStatus, daemon.Args{SFTP: conn, Thread: id, State: status, Author: author}, &t)
	return &t, err
}

func (r *remote) RetourReply(conn, id, body, status, author, version string) (*core.RetourThread, error) {
	var t core.RetourThread
	err := r.call(daemon.OpRetoursReply, daemon.Args{SFTP: conn, Thread: id, Body: body, State: status, Author: author, Version: version}, &t)
	return &t, err
}

// --- Passerelle DONNÉES médiée (lab.apcom 2.0, 1.24) ---

func (r *remote) LabdataAgentDoc(conn, slug string) (*core.LabdataAgentDoc, error) {
	var d core.LabdataAgentDoc
	err := r.call(daemon.OpLabdataAgent, daemon.Args{SFTP: conn, Slug: slug}, &d)
	return &d, err
}

func (r *remote) LabdataHealth(conn, slug string) (*core.LabdataHealth, error) {
	var h core.LabdataHealth
	err := r.call(daemon.OpLabdataHealth, daemon.Args{SFTP: conn, Slug: slug}, &h)
	return &h, err
}

func (r *remote) LabdataList(conn, slug, coll string, page, perPage int, filter, sort string) (*core.LabdataRecordList, error) {
	var l core.LabdataRecordList
	err := r.call(daemon.OpLabdataList, daemon.Args{SFTP: conn, Slug: slug, Coll: coll, Page: page, PerPage: perPage, Filter: filter, Sort: sort}, &l)
	return &l, err
}

func (r *remote) LabdataGet(conn, slug, coll, id string) (*core.LabdataRecord, error) {
	var rec core.LabdataRecord
	err := r.call(daemon.OpLabdataGet, daemon.Args{SFTP: conn, Slug: slug, Coll: coll, Record: id}, &rec)
	return &rec, err
}

func (r *remote) LabdataCreate(conn, slug, coll, data string) (*core.LabdataRecord, error) {
	var rec core.LabdataRecord
	err := r.call(daemon.OpLabdataCreate, daemon.Args{SFTP: conn, Slug: slug, Coll: coll, Data: data}, &rec)
	return &rec, err
}

func (r *remote) LabdataUpdate(conn, slug, coll, id, data string) (*core.LabdataRecord, error) {
	var rec core.LabdataRecord
	err := r.call(daemon.OpLabdataUpdate, daemon.Args{SFTP: conn, Slug: slug, Coll: coll, Record: id, Data: data}, &rec)
	return &rec, err
}

func (r *remote) LabdataDelete(conn, slug, coll, id string) (*core.LabdataDelete, error) {
	var del core.LabdataDelete
	err := r.call(daemon.OpLabdataDelete, daemon.Args{SFTP: conn, Slug: slug, Coll: coll, Record: id}, &del)
	return &del, err
}

// --- Companion lab 2.1 (1.24.1) : cadrage, boucle schéma, fichiers ---

func (r *remote) LabdataCapabilities(conn, slug string) (*core.LabdataCapabilities, error) {
	var c core.LabdataCapabilities
	err := r.call(daemon.OpLabdataCapabilities, daemon.Args{SFTP: conn, Slug: slug}, &c)
	return &c, err
}

func (r *remote) LabdataSchemaRequest(conn, slug, data string) (*core.LabdataSchemaRequest, error) {
	var sr core.LabdataSchemaRequest
	err := r.call(daemon.OpLabdataSchemaRequest, daemon.Args{SFTP: conn, Slug: slug, Data: data}, &sr)
	return &sr, err
}

func (r *remote) LabdataSchemaStatus(conn, slug, id string) (*core.LabdataSchemaRequest, error) {
	var sr core.LabdataSchemaRequest
	err := r.call(daemon.OpLabdataSchemaStatus, daemon.Args{SFTP: conn, Slug: slug, Record: id}, &sr)
	return &sr, err
}

// LabdataFileGet récupère un fichier. Le contenu binaire ne transite PAS par l'IPC JSON : le démon l'écrit
// sur disque (out requis côté IPC) et renvoie SavedTo.
func (r *remote) LabdataFileGet(conn, slug, coll, id, filename, out string) (*core.LabdataFile, error) {
	var f core.LabdataFile
	err := r.call(daemon.OpLabdataFile, daemon.Args{SFTP: conn, Slug: slug, Coll: coll, Record: id, Filename: filename, Out: out}, &f)
	return &f, err
}

func (r *remote) LabdataCreateFiles(conn, slug, coll, data string, files []daemon.FileArg) (*core.LabdataRecord, error) {
	var rec core.LabdataRecord
	err := r.call(daemon.OpLabdataCreate, daemon.Args{SFTP: conn, Slug: slug, Coll: coll, Data: data, Files: files}, &rec)
	return &rec, err
}

func (r *remote) LabdataUpdateFiles(conn, slug, coll, id, data string, files []daemon.FileArg) (*core.LabdataRecord, error) {
	var rec core.LabdataRecord
	err := r.call(daemon.OpLabdataUpdate, daemon.Args{SFTP: conn, Slug: slug, Coll: coll, Record: id, Data: data, Files: files}, &rec)
	return &rec, err
}

// --- Surface FICHIER du companion lab (1.24.3) : manifeste, lecture, publication, réorganisation, suppression ---

func (r *remote) LabManifest(conn, slug, subpath string, hash bool, ifNoneMatch string) (*core.LabManifest, error) {
	var m core.LabManifest
	err := r.call(daemon.OpLabManifest, daemon.Args{SFTP: conn, Slug: slug, Path: subpath, Hash: hash, IfNoneMatch: ifNoneMatch}, &m)
	return &m, err
}

func (r *remote) LabFileRead(conn, slug, path, ifNoneMatch, out string) (*core.LabFile, error) {
	var f core.LabFile
	err := r.call(daemon.OpLabFileRead, daemon.Args{SFTP: conn, Slug: slug, Path: path, IfNoneMatch: ifNoneMatch, Out: out}, &f)
	return &f, err
}

func (r *remote) LabFilePut(conn, slug, path, srcLocal, ifMatch, onExist string) (*core.LabFileWrite, error) {
	var w core.LabFileWrite
	err := r.call(daemon.OpLabFileWrite, daemon.Args{SFTP: conn, Slug: slug, Path: path, Local: srcLocal, IfMatch: ifMatch, OnExist: onExist}, &w)
	return &w, err
}

func (r *remote) LabFileMove(conn, slug, from, to, ifMatch, onExist string) (*core.LabFileMoveResult, error) {
	var m core.LabFileMoveResult
	err := r.call(daemon.OpLabFileMove, daemon.Args{SFTP: conn, Slug: slug, From: from, To: to, IfMatch: ifMatch, OnExist: onExist}, &m)
	return &m, err
}

func (r *remote) LabFileDelete(conn, slug, path string) (*core.LabFileDeleteResult, error) {
	var d core.LabFileDeleteResult
	err := r.call(daemon.OpLabFileDelete, daemon.Args{SFTP: conn, Slug: slug, Path: path}, &d)
	return &d, err
}

// --- Sauvegardes git → cloud (v1.10) ---

func (r *remote) Backups() ([]config.BackupPlan, error) {
	var x []config.BackupPlan
	err := r.call(daemon.OpBackupList, daemon.Args{}, &x)
	return x, err
}

func (r *remote) AddBackupPlan(name, repoPath, cloud, dest string) error {
	return r.call(daemon.OpBackupAdd, daemon.Args{Name: name, Path: repoPath, Cloud: cloud, Dest: dest}, nil)
}

func (r *remote) RemoveBackupPlan(name string) error {
	return r.call(daemon.OpBackupRemove, daemon.Args{Name: name}, nil)
}

func (r *remote) RunBackup(name string) (string, error) {
	return r.callStr(daemon.OpBackupRun, "path", daemon.Args{Name: name})
}

// --- KERNEL (v1.11) : la mémoire, lisible ---

func (r *remote) Kernels() ([]core.KernelInfo, error) {
	var v []core.KernelInfo
	return v, r.call(daemon.OpKernelList, daemon.Args{}, &v)
}

func (r *remote) KernelStatus(name string) (*core.KernelStatus, error) {
	var x core.KernelStatus
	if err := r.call(daemon.OpKernelStatus, daemon.Args{Name: name}, &x); err != nil {
		return nil, err
	}
	return &x, nil
}

func (r *remote) KernelContents(name string) ([]core.KernelEntry, error) {
	var v []core.KernelEntry
	return v, r.call(daemon.OpKernelContents, daemon.Args{Name: name}, &v)
}

func (r *remote) KernelPull(name string) (string, error) {
	return r.callStr(daemon.OpKernelPull, "output", daemon.Args{Name: name})
}

func (r *remote) KernelSave(name, message string) (*core.SyncResult, error) {
	var x core.SyncResult
	if err := r.call(daemon.OpKernelSave, daemon.Args{Name: name, Message: message}, &x); err != nil {
		return nil, err
	}
	return &x, nil
}

// --- SPOKES (v1.11) ---

func (r *remote) Spokes() ([]config.Spoke, error) {
	var v []config.Spoke
	return v, r.call(daemon.OpSpokeList, daemon.Args{}, &v)
}

func (r *remote) SpokeStatus(name string) (*core.KernelStatus, error) {
	var x core.KernelStatus
	if err := r.call(daemon.OpSpokeStatus, daemon.Args{Name: name}, &x); err != nil {
		return nil, err
	}
	return &x, nil
}

func (r *remote) SpokeContents(name string) ([]core.KernelEntry, error) {
	var v []core.KernelEntry
	return v, r.call(daemon.OpSpokeContents, daemon.Args{Name: name}, &v)
}

func (r *remote) SpokePull(name string) (string, error) {
	return r.callStr(daemon.OpSpokePull, "output", daemon.Args{Name: name})
}

func (r *remote) SpokeSave(name, message string) (*core.SyncResult, error) {
	var x core.SyncResult
	if err := r.call(daemon.OpSpokeSave, daemon.Args{Name: name, Message: message}, &x); err != nil {
		return nil, err
	}
	return &x, nil
}
