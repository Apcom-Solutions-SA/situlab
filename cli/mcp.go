// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA

package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"situlab/internal/config"
	"situlab/internal/core"
	"situlab/internal/daemon"
	"situlab/internal/nav"

	"github.com/spf13/cobra"
)

// Frontal MCP (Model Context Protocol) — 3ᵉ accès de SituLab, à parité GUI/CLI.
//
// `situlab mcp` démarre un serveur MCP local sur stdio (JSON-RPC 2.0, messages délimités
// par des retours-ligne). C'est un ADAPTATEUR MINCE : aucune logique métier ici — chaque
// outil relaie au démon résident via le même client que la CLI (`remote`). Donc le modèle
// de sécurité est identique : lectures libres (session déverrouillée), mutations distantes
// sous PIN confirmé dans la fenêtre du bureau (l'agent prépare, l'humain débloque). Le PIN
// ne transite jamais par le socket ni par MCP.
//
// Implémentation volontairement sans dépendance externe (le protocole MCP tient en quelques
// méthodes : initialize, tools/list, tools/call, ping).

const mcpProtocolVersion = "2024-11-05"

// mcpTool décrit un outil exposé : nom, description, schéma d'entrée JSON, et exécuteur.
type mcpTool struct {
	Name    string
	Desc    string
	Schema  map[string]any
	Handler func(args map[string]any) (any, error)
}

// --- Cadre JSON-RPC 2.0 ---

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func cmdMCP() *cobra.Command {
	c := &cobra.Command{
		Use:   "mcp",
		Short: "Démarre le serveur MCP (stdio) pour les agents IA, lectures libres, mutations sous PIN",
		Long: "Serveur MCP local sur stdio. À déclarer dans un client MCP (Cursor, Claude Desktop, …) :\n" +
			"  commande : situlab   argument : mcp\n" +
			"Les mutations distantes ouvrent la fenêtre PIN sur le poste (consentement humain).\n" +
			"Toute mutation accepte un argument facultatif « intent » : une phrase expliquant POURQUOI, affichée dans la fenêtre PIN à côté des actions que SituLab constate.",
		SilenceUsage:  true,
		SilenceErrors: true,
		Args:          cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runMCP(os.Stdin, os.Stdout)
		},
	}
	return c
}

// mcpInstructions est la consigne d'accueil remise à l'agent : la fiche à lire et la route du navigateur.
func mcpInstructions() string {
	text := "SituLab est la porte unique vers le git, les clouds et la mémoire (KERNEL, spokes) de l'utilisateur. " +
		"Lecture : session déverrouillée. Écriture : SituLab demande le PIN à l'utilisateur, sur son poste, selon ses réglages."
	if p := config.AgentsDocPath(); fileExists(p) {
		text += " Lis d'abord la fiche : " + p + "."
	}
	return text + " Navigateur : nav_status dit lequel est appairé et relié, nav_page demande une page à l'utilisateur."
}

func fileExists(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && !fi.IsDir()
}

// runMCP lit les requêtes JSON-RPC ligne par ligne et écrit les réponses sur out. Seules
// des trames JSON-RPC sont émises sur stdout ; toute trace éventuelle irait sur stderr.
func runMCP(in io.Reader, out io.Writer) error {
	clientActor = "mcp" // les relais au démon seront journalisés comme venant du MCP
	tools := mcpTools()
	byName := map[string]mcpTool{}
	for _, t := range tools {
		byName[t.Name] = t
	}

	input := readLines(in)
	enc := json.NewEncoder(out)

	send := func(resp rpcResponse) {
		resp.JSONRPC = "2.0"
		_ = enc.Encode(resp) // Encoder ajoute le retour-ligne (délimiteur stdio)
	}

	for line, more := input.next(); more; line, more = input.next() {
		var req rpcRequest
		if err := json.Unmarshal(line, &req); err != nil {
			send(rpcResponse{Error: &rpcError{Code: -32700, Message: "JSON invalide"}})
			continue
		}
		// Notification (sans id) : on ne répond pas (ex. notifications/initialized).
		notification := len(req.ID) == 0

		switch req.Method {
		case "initialize":
			setClientName(req.Params)
			send(rpcResponse{ID: req.ID, Result: map[string]any{
				"protocolVersion": mcpProtocolVersion,
				"capabilities":    map[string]any{"tools": map[string]any{}},
				"serverInfo":      map[string]any{"name": "situlab", "version": version},
				"instructions":    mcpInstructions(),
			}})
		case "ping":
			send(rpcResponse{ID: req.ID, Result: map[string]any{}})
		case "notifications/initialized", "notifications/cancelled":
			// rien
		case "tools/list":
			list := make([]map[string]any, 0, len(tools))
			for _, t := range tools {
				list = append(list, map[string]any{
					"name": t.Name, "description": t.Desc, "inputSchema": t.Schema,
				})
			}
			send(rpcResponse{ID: req.ID, Result: map[string]any{"tools": list}})
		case "tools/call":
			if notification {
				continue
			}
			var p struct {
				Name      string         `json:"name"`
				Arguments map[string]any `json:"arguments"`
			}
			_ = json.Unmarshal(req.Params, &p)
			t, ok := byName[p.Name]
			if !ok {
				send(rpcResponse{ID: req.ID, Result: toolError("outil inconnu : " + p.Name)})
				continue
			}
			if p.Arguments == nil {
				p.Arguments = map[string]any{}
			}
			// Point 4 : TOUTE mutation accepte un « intent » (le pourquoi), affiché dans la fenêtre PIN à
			// côté des actions que SituLab constate. On le pose pour CET appel (MCP est séquentiel) via le
			// même canal que la CLI ; vide si absent → aucune fuite vers l'appel suivant. Pur affichage.
			flagIntent = argStr(p.Arguments, "intent")
			res, err, cancelled := input.during(req.ID, func() (any, error) { return t.Handler(p.Arguments) }, func(id json.RawMessage) {
				send(rpcResponse{ID: id, Result: map[string]any{}})
			})
			if cancelled {
				continue // le client a retiré sa demande : il n'attend plus de réponse
			}
			if err != nil {
				msg := err.Error()
				if code := navCode(err); code != "" {
					msg += " (code : " + code + ")"
				}
				send(rpcResponse{ID: req.ID, Result: toolError(msg)})
				continue
			}
			send(rpcResponse{ID: req.ID, Result: toolText(res)})
		default:
			if notification {
				continue
			}
			send(rpcResponse{ID: req.ID, Error: &rpcError{Code: -32601, Message: "méthode inconnue : " + req.Method}})
		}
	}
	return input.err
}

// mcpInput lit l'entrée en continu, pour qu'un client puisse annuler un appel pendant qu'il s'exécute.
type mcpInput struct {
	lines chan []byte
	queue [][]byte // lignes reçues pendant un appel, à traiter après lui
	ended bool
	err   error // lisible une fois lines fermé
}

func readLines(in io.Reader) *mcpInput {
	m := &mcpInput{lines: make(chan []byte)}
	go func() {
		defer close(m.lines)
		sc := bufio.NewScanner(in)
		sc.Buffer(make([]byte, 0, 64*1024), 8*1024*1024) // lignes jusqu'à 8 Mo
		for sc.Scan() {
			if len(sc.Bytes()) > 0 {
				m.lines <- append([]byte(nil), sc.Bytes()...)
			}
		}
		m.err = sc.Err()
	}()
	return m
}

func (m *mcpInput) next() ([]byte, bool) {
	if len(m.queue) > 0 {
		line := m.queue[0]
		m.queue = m.queue[1:]
		return line, true
	}
	line, more := <-m.lines
	return line, more
}

// during exécute un appel en continuant de lire : un ping reçoit sa réponse, l'annulation de cet appel ou le
// départ du client arrête son contexte, le reste attend son tour.
func (m *mcpInput) during(id json.RawMessage, run func() (any, error), pong func(json.RawMessage)) (res any, err error, cancelled bool) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	callCtx = ctx
	if m.ended {
		cancel()
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		res, err = run()
	}()
	lines := m.lines
	if m.ended {
		lines = nil
	}
	for {
		select {
		case <-done:
			return res, err, cancelled
		case line, more := <-lines:
			if !more {
				m.ended, lines = true, nil
				cancel()
				continue
			}
			var req rpcRequest
			_ = json.Unmarshal(line, &req)
			switch {
			case req.Method == "ping" && len(req.ID) > 0:
				pong(req.ID)
			case req.Method == "notifications/cancelled":
				var p struct {
					ID json.RawMessage `json:"requestId"`
				}
				_ = json.Unmarshal(req.Params, &p)
				if string(p.ID) == string(id) {
					cancelled = true
					cancel()
				}
			default:
				m.queue = append(m.queue, line)
			}
		}
	}
}

// toolText emballe un résultat d'outil en contenu texte MCP (JSON lisible).
func toolText(v any) map[string]any {
	var text string
	switch s := v.(type) {
	case *nav.Packet:
		return packetContent(s)
	case string:
		text = s
	default:
		b, err := json.MarshalIndent(v, "", "  ")
		if err != nil {
			text = fmt.Sprintf("%v", v)
		} else {
			text = string(b)
		}
	}
	return map[string]any{"content": []map[string]any{{"type": "text", "text": text}}}
}

// toolError emballe une erreur d'outil (isError=true) — le PIN refusé/requis arrive ici.
func toolError(msg string) map[string]any {
	return map[string]any{
		"content": []map[string]any{{"type": "text", "text": "Erreur : " + msg}},
		"isError": true,
	}
}

// --- Aides d'extraction d'arguments ---

func argStr(a map[string]any, k string) string {
	if v, ok := a[k].(string); ok {
		return v
	}
	return ""
}

func argInt(a map[string]any, k string) int {
	switch v := a[k].(type) {
	case float64:
		return int(v)
	case int:
		return v
	}
	return 0
}

func argBool(a map[string]any, k string, def bool) bool {
	if v, ok := a[k].(bool); ok {
		return v
	}
	return def
}

// schéma JSON d'entrée (helper).
func obj(props map[string]any, required ...string) map[string]any {
	if props == nil {
		props = map[string]any{}
	}
	m := map[string]any{"type": "object", "properties": props}
	if len(required) > 0 {
		m["required"] = required
	}
	return m
}
func strProp(desc string) map[string]any {
	return map[string]any{"type": "string", "description": desc}
}
func intProp(desc string) map[string]any {
	return map[string]any{"type": "integer", "description": desc}
}
func boolProp(desc string) map[string]any {
	return map[string]any{"type": "boolean", "description": desc}
}
func objProp(desc string) map[string]any {
	return map[string]any{"type": "object", "description": desc}
}

// labdataFilesProp : schéma du tableau de parts fichier labdata (multipart). path = chemin LOCAL lu par
// SituLab (le contenu n'est jamais remis à l'agent).
func labdataFilesProp() map[string]any {
	return map[string]any{
		"type":        "array",
		"description": "parts fichier (multipart) : [{field, path}] où path est un chemin LOCAL lu par SituLab",
		"items":       obj(map[string]any{"field": strProp("nom du champ fichier"), "path": strProp("chemin local du fichier")}, "field", "path"),
	}
}

// argJSON extrait un argument « objet » et le rend en chaîne JSON compacte : un client MCP l'envoie en
// objet natif (map), un autre en chaîne JSON — les deux sont acceptés. Vide si absent.
func argJSON(a map[string]any, k string) string {
	switch v := a[k].(type) {
	case nil:
		return ""
	case string:
		return v
	default:
		b, err := json.Marshal(v)
		if err != nil {
			return ""
		}
		return string(b)
	}
}

var instProp = strProp("Instance ciblée (vide = instance par défaut).")

// ok renvoie un petit objet de statut pour les mutations sans valeur de retour.
func ok() map[string]any { return map[string]any{"status": "ok"} }

// mcpTools déclare les outils exposés (mêmes capacités noyau que la CLI). Lectures sans PIN ;
// mutations distantes sous PIN (la fenêtre du bureau s'ouvre, l'humain confirme).
func mcpTools() []mcpTool {
	return append(mcpNavTools(), []mcpTool{
		// --- Lectures ---
		{"whoami", "Qui suis-je sur l'instance (compte, droits).", obj(map[string]any{"instance": instProp}),
			func(a map[string]any) (any, error) { return svc.Whoami(argStr(a, "instance")) }},
		{"instance_list", "Liste les instances git configurées.", obj(nil),
			func(a map[string]any) (any, error) { return svc.Instances() }},
		{"dashboard", "Vue unifiée : dépôts distants + clones locaux et leur état.", obj(map[string]any{"instance": instProp}),
			func(a map[string]any) (any, error) { return svc.Dashboard(argStr(a, "instance")) }},
		{"repo_list", "Liste les dépôts accessibles (y compris via organisations).", obj(map[string]any{"instance": instProp}),
			func(a map[string]any) (any, error) { return svc.Repos(argStr(a, "instance")) }},
		{"repo_view", "Détail d'un dépôt.", obj(map[string]any{"instance": instProp, "owner": strProp("propriétaire"), "repo": strProp("nom du dépôt")}, "owner", "repo"),
			func(a map[string]any) (any, error) {
				return svc.ViewRepo(argStr(a, "instance"), argStr(a, "owner"), argStr(a, "repo"))
			}},
		{"repo_branches", "Branches distantes d'un dépôt.", obj(map[string]any{"instance": instProp, "owner": strProp(""), "repo": strProp("")}, "owner", "repo"),
			func(a map[string]any) (any, error) {
				return svc.RepoBranches(argStr(a, "instance"), argStr(a, "owner"), argStr(a, "repo"))
			}},
		{"repo_tags", "Tags/versions d'un dépôt.", obj(map[string]any{"instance": instProp, "owner": strProp(""), "repo": strProp("")}, "owner", "repo"),
			func(a map[string]any) (any, error) {
				return svc.RepoTags(argStr(a, "instance"), argStr(a, "owner"), argStr(a, "repo"))
			}},
		{"repo_commits", "Commits d'une référence.", obj(map[string]any{"instance": instProp, "owner": strProp(""), "repo": strProp(""), "ref": strProp("branche/tag/sha"), "limit": intProp("nombre max")}, "owner", "repo"),
			func(a map[string]any) (any, error) {
				return svc.RepoCommits(argStr(a, "instance"), argStr(a, "owner"), argStr(a, "repo"), argStr(a, "ref"), argInt(a, "limit"))
			}},
		{"repo_tree", "Arborescence d'un dossier (path vide = racine).", obj(map[string]any{"instance": instProp, "owner": strProp(""), "repo": strProp(""), "path": strProp("chemin"), "ref": strProp("référence")}, "owner", "repo"),
			func(a map[string]any) (any, error) {
				return svc.RepoContents(argStr(a, "instance"), argStr(a, "owner"), argStr(a, "repo"), argStr(a, "path"), argStr(a, "ref"))
			}},
		{"repo_file", "Contenu texte d'un fichier.", obj(map[string]any{"instance": instProp, "owner": strProp(""), "repo": strProp(""), "path": strProp("chemin"), "ref": strProp("référence")}, "owner", "repo", "path"),
			func(a map[string]any) (any, error) {
				return svc.RepoFile(argStr(a, "instance"), argStr(a, "owner"), argStr(a, "repo"), argStr(a, "path"), argStr(a, "ref"))
			}},
		{"org_list", "Liste les organisations.", obj(map[string]any{"instance": instProp}),
			func(a map[string]any) (any, error) { return svc.Orgs(argStr(a, "instance")) }},
		{"issue_list", "Liste les issues (state: open|closed|all).", obj(map[string]any{"instance": instProp, "owner": strProp(""), "repo": strProp(""), "state": strProp("open|closed|all")}, "owner", "repo"),
			func(a map[string]any) (any, error) {
				return svc.RepoIssues(argStr(a, "instance"), argStr(a, "owner"), argStr(a, "repo"), argStr(a, "state"))
			}},
		{"pull_list", "Liste les demandes de fusion (state: open|closed|all).", obj(map[string]any{"instance": instProp, "owner": strProp(""), "repo": strProp(""), "state": strProp("open|closed|all")}, "owner", "repo"),
			func(a map[string]any) (any, error) {
				return svc.RepoPulls(argStr(a, "instance"), argStr(a, "owner"), argStr(a, "repo"), argStr(a, "state"))
			}},
		{"local_status", "État git d'un dépôt local (chemin).", obj(map[string]any{"path": strProp("chemin du dossier local")}, "path"),
			func(a map[string]any) (any, error) { return svc.LocalStatus(argStr(a, "path")) }},
		{"attest_status", "Signature de garantie « SituLab approved » : état d'attestation des derniers commits d'un dépôt local (par commit : vérifié ou non, et par qui). Lecture.", obj(map[string]any{"path": strProp("chemin du dossier local"), "limit": intProp("nombre de commits (défaut 20)")}, "path"),
			func(a map[string]any) (any, error) { return svc.AttestHistory(argStr(a, "path"), argInt(a, "limit")) }},
		{"project_list", "Liste les projets : liens atelier↔production (v1.7). Un projet relie un dépôt atelier (dev) à des dépôts production (vitrines, jamais poussées depuis le local).", obj(nil),
			func(a map[string]any) (any, error) { return svc.Projects() }},
		{"project_status", "Équilibre d'un projet : version de l'atelier vs chaque production (équilibré / en retard de N versions). Utile pour savoir ce qui est en prod.", obj(map[string]any{"name": strProp("nom du projet")}, "name"),
			func(a map[string]any) (any, error) { return svc.ProjectStatus(argStr(a, "name")) }},
		{"project_promote", "Publie une version CHOISIE de l'atelier vers une production du projet (un commit propre, pas les détails). Vers la PRODUCTION → PIN confirmé dans la fenêtre : tu prépares, l'humain valide. prod = index de la production (0 = la première) ; from = branche atelier ; version = tag exact ; to = branche prod cible ; mode = code|tag|release (défaut tag ; attention : pousser un tag ne crée PAS seul une Release GitHub, la CI la produit).", obj(map[string]any{"name": strProp("nom du projet"), "prod": intProp("index de la production (0 = première)"), "from": strProp("branche de l'atelier (défaut : par défaut)"), "version": strProp("version/tag exact (défaut : dernier tag)"), "to": strProp("branche de la production cible (défaut : par défaut)"), "mode": strProp("méthode : code | tag (défaut) | release"), "notes": strProp("notes de version (mode release)")}, "name"),
			func(a map[string]any) (any, error) {
				return svc.ProjectPromote(argStr(a, "name"), argInt(a, "prod"), argStr(a, "from"), argStr(a, "version"), argStr(a, "to"), argStr(a, "mode"), argStr(a, "notes"))
			}},

		// --- Mutations locales (sans PIN) ---
		{"repo_clone", "Clone un dépôt distant dans un dossier local.", obj(map[string]any{"instance": instProp, "owner": strProp(""), "repo": strProp(""), "dir": strProp("dossier cible")}, "owner", "repo", "dir"),
			func(a map[string]any) (any, error) {
				return svc.Clone(argStr(a, "instance"), argStr(a, "owner"), argStr(a, "repo"), argStr(a, "dir"))
			}},
		{"repo_fetch", "Récupère les nouveautés distantes (sans fusion).", obj(map[string]any{"instance": instProp, "path": strProp("dossier local")}, "path"),
			func(a map[string]any) (any, error) { return svc.Fetch(argStr(a, "instance"), argStr(a, "path")) }},
		{"repo_pull", "Met à jour la branche locale en fast-forward.", obj(map[string]any{"instance": instProp, "path": strProp("dossier local")}, "path"),
			func(a map[string]any) (any, error) { return svc.Pull(argStr(a, "instance"), argStr(a, "path")) }},
		{"repo_commit", "Enregistre une version locale.", obj(map[string]any{"path": strProp("dossier local"), "message": strProp("message")}, "path", "message"),
			func(a map[string]any) (any, error) { return svc.Commit(argStr(a, "path"), argStr(a, "message")) }},
		{"git_branch_create", "Crée une branche locale et bascule dessus.", obj(map[string]any{"path": strProp("dossier local"), "name": strProp("nom de branche")}, "path", "name"),
			func(a map[string]any) (any, error) { return svc.GitCreateBranch(argStr(a, "path"), argStr(a, "name")) }},
		{"git_switch", "Bascule sur une branche locale existante.", obj(map[string]any{"path": strProp("dossier local"), "name": strProp("branche")}, "path", "name"),
			func(a map[string]any) (any, error) { return svc.GitSwitchBranch(argStr(a, "path"), argStr(a, "name")) }},
		{"git_branch_delete", "Supprime une branche LOCALE. Sans force, git REFUSE une branche non fusionnée (anti-perte de travail) ; force=true force la suppression. Local, pas de PIN.", obj(map[string]any{"path": strProp("dossier local"), "name": strProp("branche à supprimer"), "force": boolProp("forcer même si non fusionnée")}, "path", "name"),
			func(a map[string]any) (any, error) {
				return svc.GitDeleteBranch(argStr(a, "path"), argStr(a, "name"), argBool(a, "force", false))
			}},
		{"git_worktree_list", "Liste les arbres de travail (worktrees) d'un dépôt : travailler sur plusieurs branches en parallèle depuis un seul dépôt (dossiers distincts, même historique).", obj(map[string]any{"path": strProp("dossier local")}, "path"),
			func(a map[string]any) (any, error) { return svc.GitWorktrees(argStr(a, "path")) }},
		{"git_worktree_add", "Ajoute un worktree dans un dossier. create=true crée une NOUVELLE branche ; sinon extrait la branche/réf existante (git refuse une branche déjà ouverte ailleurs). Idéal pour une session parallèle. Local.", obj(map[string]any{"path": strProp("dossier du dépôt"), "dir": strProp("dossier cible du worktree (créé)"), "name": strProp("branche"), "create": boolProp("créer une nouvelle branche")}, "path", "dir", "name"),
			func(a map[string]any) (any, error) {
				return svc.GitWorktreeAdd(argStr(a, "path"), argStr(a, "dir"), argStr(a, "name"), argBool(a, "create", false))
			}},
		{"git_worktree_remove", "Retire un worktree (supprime son dossier). force=true si modifications non enregistrées. Local.", obj(map[string]any{"path": strProp("dossier du dépôt"), "dir": strProp("dossier du worktree à retirer"), "force": boolProp("forcer malgré des modifications")}, "path", "dir"),
			func(a map[string]any) (any, error) {
				return svc.GitWorktreeRemove(argStr(a, "path"), argStr(a, "dir"), argBool(a, "force", false))
			}},
		{"git_worktree_prune", "Nettoie les références de worktrees dont le dossier a disparu.", obj(map[string]any{"path": strProp("dossier du dépôt")}, "path"),
			func(a map[string]any) (any, error) { return svc.GitWorktreePrune(argStr(a, "path")) }},
		{"git_log", "Historique local récent (structuré).", obj(map[string]any{"path": strProp("dossier local"), "limit": intProp("nombre de commits")}, "path"),
			func(a map[string]any) (any, error) { return svc.GitLog(argStr(a, "path"), argInt(a, "limit")) }},
		{"git_discard", "Annule les modifications locales non enregistrées (DESTRUCTIF). file vide = tout.", obj(map[string]any{"path": strProp("dossier local"), "file": strProp("fichier précis (vide = tout)")}, "path"),
			func(a map[string]any) (any, error) { return svc.GitDiscard(argStr(a, "path"), argStr(a, "file")) }},
		{"git_stash_save", "Met de côté les modifications locales.", obj(map[string]any{"path": strProp("dossier local"), "message": strProp("libellé")}, "path"),
			func(a map[string]any) (any, error) { return svc.GitStashSave(argStr(a, "path"), argStr(a, "message")) }},
		{"git_stash_list", "Liste les remises de côté.", obj(map[string]any{"path": strProp("dossier local")}, "path"),
			func(a map[string]any) (any, error) { return svc.GitStashList(argStr(a, "path")) }},
		{"git_stash_pop", "Réapplique la dernière remise de côté.", obj(map[string]any{"path": strProp("dossier local")}, "path"),
			func(a map[string]any) (any, error) { return svc.GitStashPop(argStr(a, "path")) }},

		// --- Git « complet » (v1.6) : gestes de dev avancés LOCAUX (sans PIN). En cas de
		//     conflit, l'outil renvoie une erreur guidée ; résous puis ...-continue (ou ...-abort). ---
		{"git_merge", "Fusionne une branche/réf dans la branche courante (local). Conflit → résoudre puis git_commit, ou git_merge_abort.", obj(map[string]any{"path": strProp("dossier local"), "ref": strProp("branche/réf à fusionner")}, "path", "ref"),
			func(a map[string]any) (any, error) { return svc.GitMerge(argStr(a, "path"), argStr(a, "ref")) }},
		{"git_merge_abort", "Annule une fusion en cours.", obj(map[string]any{"path": strProp("dossier local")}, "path"),
			func(a map[string]any) (any, error) { return svc.GitMergeAbort(argStr(a, "path")) }},
		{"git_rebase", "Rejoue la branche courante au sommet d'une autre (local). Conflit → résoudre puis git_rebase_continue, ou git_rebase_abort.", obj(map[string]any{"path": strProp("dossier local"), "upstream": strProp("branche/réf de base")}, "path", "upstream"),
			func(a map[string]any) (any, error) { return svc.GitRebase(argStr(a, "path"), argStr(a, "upstream")) }},
		{"git_rebase_continue", "Poursuit un rebase après résolution des conflits.", obj(map[string]any{"path": strProp("dossier local")}, "path"),
			func(a map[string]any) (any, error) { return svc.GitRebaseContinue(argStr(a, "path")) }},
		{"git_rebase_abort", "Annule un rebase en cours.", obj(map[string]any{"path": strProp("dossier local")}, "path"),
			func(a map[string]any) (any, error) { return svc.GitRebaseAbort(argStr(a, "path")) }},
		{"git_cherry_pick", "Applique un commit précis sur la branche courante.", obj(map[string]any{"path": strProp("dossier local"), "commit": strProp("sha/réf du commit")}, "path", "commit"),
			func(a map[string]any) (any, error) { return svc.GitCherryPick(argStr(a, "path"), argStr(a, "commit")) }},
		{"git_cherry_pick_continue", "Poursuit un cherry-pick après résolution des conflits.", obj(map[string]any{"path": strProp("dossier local")}, "path"),
			func(a map[string]any) (any, error) { return svc.GitCherryPickContinue(argStr(a, "path")) }},
		{"git_cherry_pick_abort", "Annule un cherry-pick en cours.", obj(map[string]any{"path": strProp("dossier local")}, "path"),
			func(a map[string]any) (any, error) { return svc.GitCherryPickAbort(argStr(a, "path")) }},
		{"git_revert", "Ajoute un commit qui annule les effets d'un commit précis (non destructif).", obj(map[string]any{"path": strProp("dossier local"), "commit": strProp("sha/réf du commit")}, "path", "commit"),
			func(a map[string]any) (any, error) { return svc.GitRevert(argStr(a, "path"), argStr(a, "commit")) }},
		{"git_reset", "Déplace HEAD vers une réf (mode: soft|mixed|hard|keep|merge). hard est DESTRUCTIF (perte des modifications non enregistrées).", obj(map[string]any{"path": strProp("dossier local"), "ref": strProp("commit/réf cible"), "mode": strProp("soft|mixed|hard|keep|merge (défaut mixed)")}, "path", "ref"),
			func(a map[string]any) (any, error) {
				mode := argStr(a, "mode")
				if mode == "" {
					mode = "mixed"
				}
				return svc.GitReset(argStr(a, "path"), mode, argStr(a, "ref"))
			}},
		{"git_amend", "Réécrit le dernier commit (intègre l'arbre courant ; message vide = conserver). À n'utiliser que sur un commit non publié.", obj(map[string]any{"path": strProp("dossier local"), "message": strProp("nouveau message (vide = conserver)")}, "path"),
			func(a map[string]any) (any, error) { return svc.GitAmend(argStr(a, "path"), argStr(a, "message")) }},
		{"git_commit_paths", "Enregistre UNIQUEMENT les chemins indiqués (staging sélectif, évite les fichiers parasites).", obj(map[string]any{"path": strProp("dossier local"), "message": strProp("message"), "paths": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "chemins à enregistrer"}}, "path", "message", "paths"),
			func(a map[string]any) (any, error) {
				return svc.GitCommitPaths(argStr(a, "path"), argStr(a, "message"), argStrSlice(a, "paths"))
			}},
		{"git_tag_create", "Crée un tag LOCAL (annoté si message). Publier ensuite avec git_push_tag.", obj(map[string]any{"path": strProp("dossier local"), "name": strProp("nom du tag"), "message": strProp("annotation (vide = tag léger)")}, "path", "name"),
			func(a map[string]any) (any, error) {
				return svc.GitTagCreate(argStr(a, "path"), argStr(a, "name"), argStr(a, "message"))
			}},

		// --- Mutations distantes (PIN requis : fenêtre sur le poste) ---
		{"repo_push", "Pousse la branche locale vers le distant. PIN requis.", obj(map[string]any{"instance": instProp, "path": strProp("dossier local")}, "path"),
			func(a map[string]any) (any, error) { return svc.Push(argStr(a, "instance"), argStr(a, "path")) }},
		{"repo_sync", "Synchronise un dépôt local : enregistre les modifications, récupère les nouveautés, puis envoie en ligne (geste unique). PIN requis.", obj(map[string]any{"instance": instProp, "path": strProp("dossier local"), "message": strProp("description de la version (sinon libellé daté)")}, "path"),
			func(a map[string]any) (any, error) {
				return svc.Synchronize(argStr(a, "instance"), argStr(a, "path"), argStr(a, "message"))
			}},
		{"git_push_force", "Pousse la branche courante en force sûr (--force-with-lease) après un rebase/amend : refuse d'écraser un travail distant apparu entre-temps. PIN requis.", obj(map[string]any{"instance": instProp, "path": strProp("dossier local")}, "path"),
			func(a map[string]any) (any, error) { return svc.GitPushForce(argStr(a, "instance"), argStr(a, "path")) }},
		{"git_push_tag", "Publie un tag vers le serveur. PIN requis.", obj(map[string]any{"instance": instProp, "path": strProp("dossier local"), "tag": strProp("nom du tag")}, "path", "tag"),
			func(a map[string]any) (any, error) {
				return svc.GitPushTag(argStr(a, "instance"), argStr(a, "path"), argStr(a, "tag"))
			}},
		{"repo_create", "Crée un dépôt distant (org recommandé). PIN requis.", obj(map[string]any{"instance": instProp, "org": strProp("organisation (vide = perso)"), "name": strProp("nom"), "description": strProp("description"), "private": boolProp("privé (défaut true)")}, "name"),
			func(a map[string]any) (any, error) {
				return svc.CreateRepo(argStr(a, "instance"), argStr(a, "org"), argStr(a, "name"), argStr(a, "description"), argBool(a, "private", true))
			}},
		{"repo_delete", "Supprime définitivement un dépôt distant. PIN requis.", obj(map[string]any{"instance": instProp, "owner": strProp(""), "repo": strProp("")}, "owner", "repo"),
			func(a map[string]any) (any, error) {
				return ok(), svc.DeleteRepo(argStr(a, "instance"), argStr(a, "owner"), argStr(a, "repo"))
			}},
		{"issue_create", "Crée une issue. PIN requis.", obj(map[string]any{"instance": instProp, "owner": strProp(""), "repo": strProp(""), "title": strProp("titre"), "body": strProp("description")}, "owner", "repo", "title"),
			func(a map[string]any) (any, error) {
				return svc.CreateIssue(argStr(a, "instance"), argStr(a, "owner"), argStr(a, "repo"), argStr(a, "title"), argStr(a, "body"))
			}},
		{"issue_comment", "Commente une issue/PR. PIN requis.", obj(map[string]any{"instance": instProp, "owner": strProp(""), "repo": strProp(""), "index": intProp("numéro"), "body": strProp("contenu")}, "owner", "repo", "index", "body"),
			func(a map[string]any) (any, error) {
				return ok(), svc.CommentIssue(argStr(a, "instance"), argStr(a, "owner"), argStr(a, "repo"), argInt(a, "index"), argStr(a, "body"))
			}},
		{"issue_close", "Ferme une issue. PIN requis.", obj(map[string]any{"instance": instProp, "owner": strProp(""), "repo": strProp(""), "index": intProp("numéro")}, "owner", "repo", "index"),
			func(a map[string]any) (any, error) {
				return ok(), svc.SetIssueState(argStr(a, "instance"), argStr(a, "owner"), argStr(a, "repo"), argInt(a, "index"), "closed")
			}},
		{"issue_reopen", "Rouvre une issue. PIN requis.", obj(map[string]any{"instance": instProp, "owner": strProp(""), "repo": strProp(""), "index": intProp("numéro")}, "owner", "repo", "index"),
			func(a map[string]any) (any, error) {
				return ok(), svc.SetIssueState(argStr(a, "instance"), argStr(a, "owner"), argStr(a, "repo"), argInt(a, "index"), "open")
			}},
		{"issue_edit", "Modifie titre/corps d'une issue. PIN requis.", obj(map[string]any{"instance": instProp, "owner": strProp(""), "repo": strProp(""), "index": intProp("numéro"), "title": strProp("titre"), "body": strProp("corps")}, "owner", "repo", "index"),
			func(a map[string]any) (any, error) {
				return ok(), svc.EditIssue(argStr(a, "instance"), argStr(a, "owner"), argStr(a, "repo"), argInt(a, "index"), argStr(a, "title"), argStr(a, "body"))
			}},
		{"pull_create", "Ouvre une demande de fusion. PIN requis.", obj(map[string]any{"instance": instProp, "owner": strProp(""), "repo": strProp(""), "title": strProp("titre"), "head": strProp("branche source"), "base": strProp("branche cible"), "body": strProp("description")}, "owner", "repo", "title", "head", "base"),
			func(a map[string]any) (any, error) {
				return svc.CreatePull(argStr(a, "instance"), argStr(a, "owner"), argStr(a, "repo"), argStr(a, "title"), argStr(a, "head"), argStr(a, "base"), argStr(a, "body"))
			}},
		{"pull_merge", "Fusionne une demande de fusion (method: merge|rebase|squash). PIN requis.", obj(map[string]any{"instance": instProp, "owner": strProp(""), "repo": strProp(""), "index": intProp("numéro"), "method": strProp("merge|rebase|squash")}, "owner", "repo", "index"),
			func(a map[string]any) (any, error) {
				return ok(), svc.MergePull(argStr(a, "instance"), argStr(a, "owner"), argStr(a, "repo"), argInt(a, "index"), argStr(a, "method"))
			}},

		// --- PR : détail / diff / fichiers (lecture) ; revue / état / édition (PIN) ---
		{"pull_detail", "Détail d'une demande de fusion (état, mergeable, branches).", obj(map[string]any{"instance": instProp, "owner": strProp(""), "repo": strProp(""), "index": intProp("numéro")}, "owner", "repo", "index"),
			func(a map[string]any) (any, error) {
				return svc.PullDetail(argStr(a, "instance"), argStr(a, "owner"), argStr(a, "repo"), argInt(a, "index"))
			}},
		{"pull_diff", "Diff unifié d'une demande de fusion (texte).", obj(map[string]any{"instance": instProp, "owner": strProp(""), "repo": strProp(""), "index": intProp("numéro")}, "owner", "repo", "index"),
			func(a map[string]any) (any, error) {
				return svc.PullDiff(argStr(a, "instance"), argStr(a, "owner"), argStr(a, "repo"), argInt(a, "index"))
			}},
		{"pull_files", "Fichiers modifiés par une demande de fusion.", obj(map[string]any{"instance": instProp, "owner": strProp(""), "repo": strProp(""), "index": intProp("numéro")}, "owner", "repo", "index"),
			func(a map[string]any) (any, error) {
				return svc.PullFiles(argStr(a, "instance"), argStr(a, "owner"), argStr(a, "repo"), argInt(a, "index"))
			}},
		{"pull_review", "Dépose une revue (event: APPROVED|REQUEST_CHANGES|COMMENT). PIN requis.", obj(map[string]any{"instance": instProp, "owner": strProp(""), "repo": strProp(""), "index": intProp("numéro"), "event": strProp("APPROVED|REQUEST_CHANGES|COMMENT"), "body": strProp("commentaire")}, "owner", "repo", "index", "event"),
			func(a map[string]any) (any, error) {
				return ok(), svc.ReviewPull(argStr(a, "instance"), argStr(a, "owner"), argStr(a, "repo"), argInt(a, "index"), argStr(a, "event"), argStr(a, "body"))
			}},
		{"pull_close", "Ferme une demande de fusion sans la fusionner. PIN requis.", obj(map[string]any{"instance": instProp, "owner": strProp(""), "repo": strProp(""), "index": intProp("numéro")}, "owner", "repo", "index"),
			func(a map[string]any) (any, error) {
				return ok(), svc.SetPullState(argStr(a, "instance"), argStr(a, "owner"), argStr(a, "repo"), argInt(a, "index"), "closed")
			}},
		{"pull_edit", "Modifie titre/corps d'une demande de fusion. PIN requis.", obj(map[string]any{"instance": instProp, "owner": strProp(""), "repo": strProp(""), "index": intProp("numéro"), "title": strProp("titre"), "body": strProp("corps")}, "owner", "repo", "index"),
			func(a map[string]any) (any, error) {
				return ok(), svc.EditPull(argStr(a, "instance"), argStr(a, "owner"), argStr(a, "repo"), argInt(a, "index"), argStr(a, "title"), argStr(a, "body"))
			}},

		// --- Releases & tags ---
		{"release_list", "Liste les versions (id, tag, titre) d'un dépôt. L'id sert à release_delete.", obj(map[string]any{"instance": instProp, "owner": strProp(""), "repo": strProp("")}, "owner", "repo"),
			func(a map[string]any) (any, error) {
				return svc.RepoReleases(argStr(a, "instance"), argStr(a, "owner"), argStr(a, "repo"))
			}},
		{"release_create", "Publie une version (tag). PIN requis.", obj(map[string]any{"instance": instProp, "owner": strProp(""), "repo": strProp(""), "tag": strProp("nom du tag"), "name": strProp("titre"), "body": strProp("notes"), "target": strProp("branche/commit cible"), "draft": boolProp("brouillon"), "prerelease": boolProp("pré-version")}, "owner", "repo", "tag"),
			func(a map[string]any) (any, error) {
				return svc.CreateRelease(argStr(a, "instance"), argStr(a, "owner"), argStr(a, "repo"), argStr(a, "tag"), argStr(a, "name"), argStr(a, "body"), argStr(a, "target"), argBool(a, "draft", false), argBool(a, "prerelease", false))
			}},
		{"release_delete", "Supprime une version par son id. PIN requis.", obj(map[string]any{"instance": instProp, "owner": strProp(""), "repo": strProp(""), "id": intProp("identifiant de la release")}, "owner", "repo", "id"),
			func(a map[string]any) (any, error) {
				return ok(), svc.DeleteRelease(argStr(a, "instance"), argStr(a, "owner"), argStr(a, "repo"), int64(argInt(a, "id")))
			}},
		{"tag_create", "Crée un tag. PIN requis.", obj(map[string]any{"instance": instProp, "owner": strProp(""), "repo": strProp(""), "tag": strProp("nom du tag"), "target": strProp("branche/commit cible")}, "owner", "repo", "tag"),
			func(a map[string]any) (any, error) {
				return ok(), svc.CreateTag(argStr(a, "instance"), argStr(a, "owner"), argStr(a, "repo"), argStr(a, "tag"), argStr(a, "target"))
			}},
		{"tag_delete", "Supprime un tag. PIN requis.", obj(map[string]any{"instance": instProp, "owner": strProp(""), "repo": strProp(""), "tag": strProp("nom du tag")}, "owner", "repo", "tag"),
			func(a map[string]any) (any, error) {
				return ok(), svc.DeleteTag(argStr(a, "instance"), argStr(a, "owner"), argStr(a, "repo"), argStr(a, "tag"))
			}},

		// --- Réglages de dépôt (PIN) ---
		{"repo_rename", "Renomme un dépôt. PIN requis.", obj(map[string]any{"instance": instProp, "owner": strProp(""), "repo": strProp(""), "new_name": strProp("nouveau nom")}, "owner", "repo", "new_name"),
			func(a map[string]any) (any, error) {
				return svc.RenameRepo(argStr(a, "instance"), argStr(a, "owner"), argStr(a, "repo"), argStr(a, "new_name"))
			}},
		{"repo_visibility", "Change la visibilité (private: true/false). PIN requis.", obj(map[string]any{"instance": instProp, "owner": strProp(""), "repo": strProp(""), "private": boolProp("privé")}, "owner", "repo", "private"),
			func(a map[string]any) (any, error) {
				return svc.SetRepoVisibility(argStr(a, "instance"), argStr(a, "owner"), argStr(a, "repo"), argBool(a, "private", true))
			}},
		{"repo_archive", "Archive/désarchive un dépôt. PIN requis.", obj(map[string]any{"instance": instProp, "owner": strProp(""), "repo": strProp(""), "archived": boolProp("archivé")}, "owner", "repo", "archived"),
			func(a map[string]any) (any, error) {
				return svc.ArchiveRepo(argStr(a, "instance"), argStr(a, "owner"), argStr(a, "repo"), argBool(a, "archived", true))
			}},
		{"repo_default_branch", "Change la branche par défaut. PIN requis.", obj(map[string]any{"instance": instProp, "owner": strProp(""), "repo": strProp(""), "branch": strProp("branche")}, "owner", "repo", "branch"),
			func(a map[string]any) (any, error) {
				return svc.SetDefaultBranch(argStr(a, "instance"), argStr(a, "owner"), argStr(a, "repo"), argStr(a, "branch"))
			}},
		{"repo_delete_branch", "Supprime une branche distante (refuse la branche par défaut). PIN requis.", obj(map[string]any{"instance": instProp, "owner": strProp(""), "repo": strProp(""), "branch": strProp("branche à supprimer")}, "owner", "repo", "branch"),
			func(a map[string]any) (any, error) {
				return ok(), svc.DeleteRemoteBranch(argStr(a, "instance"), argStr(a, "owner"), argStr(a, "repo"), argStr(a, "branch"))
			}},

		// --- Labels / assignés / milestones ---
		{"label_list", "Liste les étiquettes d'un dépôt.", obj(map[string]any{"instance": instProp, "owner": strProp(""), "repo": strProp("")}, "owner", "repo"),
			func(a map[string]any) (any, error) {
				return svc.RepoLabels(argStr(a, "instance"), argStr(a, "owner"), argStr(a, "repo"))
			}},
		{"milestone_list", "Liste les jalons d'un dépôt.", obj(map[string]any{"instance": instProp, "owner": strProp(""), "repo": strProp("")}, "owner", "repo"),
			func(a map[string]any) (any, error) {
				return svc.RepoMilestones(argStr(a, "instance"), argStr(a, "owner"), argStr(a, "repo"))
			}},
		{"issue_set_labels", "Remplace les étiquettes d'une issue (par noms). PIN requis.", obj(map[string]any{"instance": instProp, "owner": strProp(""), "repo": strProp(""), "index": intProp("numéro"), "labels": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "noms d'étiquettes"}}, "owner", "repo", "index", "labels"),
			func(a map[string]any) (any, error) {
				return ok(), svc.SetIssueLabels(argStr(a, "instance"), argStr(a, "owner"), argStr(a, "repo"), argInt(a, "index"), argStrSlice(a, "labels"))
			}},
		{"issue_set_assignees", "Remplace les assignés d'une issue (par logins). PIN requis.", obj(map[string]any{"instance": instProp, "owner": strProp(""), "repo": strProp(""), "index": intProp("numéro"), "assignees": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "identifiants"}}, "owner", "repo", "index", "assignees"),
			func(a map[string]any) (any, error) {
				return ok(), svc.SetIssueAssignees(argStr(a, "instance"), argStr(a, "owner"), argStr(a, "repo"), argInt(a, "index"), argStrSlice(a, "assignees"))
			}},
		{"issue_set_milestone", "Fixe (ou retire avec 0) le jalon d'une issue. PIN requis.", obj(map[string]any{"instance": instProp, "owner": strProp(""), "repo": strProp(""), "index": intProp("numéro"), "milestone_id": intProp("id du jalon (0 = retirer)")}, "owner", "repo", "index", "milestone_id"),
			func(a map[string]any) (any, error) {
				return ok(), svc.SetIssueMilestone(argStr(a, "instance"), argStr(a, "owner"), argStr(a, "repo"), argInt(a, "index"), int64(argInt(a, "milestone_id")))
			}},

		// --- CORPUS : clouds de fichiers souverains (v1.10) ---
		// L'agent ne voit QUE les dossiers autorisés par l'humain (allowlist imposée par le démon).
		// Lectures = session déverrouillée ; écritures = politique PIN de la connexion.
		{"cloud_connections", "Liste les connexions cloud (CORPUS) configurées (noms/types, aucun secret).", obj(map[string]any{}),
			func(a map[string]any) (any, error) { return svc.FileClouds() }},
		{"cloud_allowed_dirs", "Dossiers que l'humain autorise l'IA à consulter sur une connexion, tes points d'entrée.", obj(map[string]any{"cloud": strProp("connexion cloud (vide = défaut)")}),
			func(a map[string]any) (any, error) { return svc.CloudAllowedDirs(argStr(a, "cloud")) }},
		{"cloud_policy", "Tes droits résolus sur un chemin cloud, pour l'envoi, la suppression et la gestion des droits. Trois niveaux : none (autorisé sans PIN), pin (PIN requis dans la fenêtre), forbid (interdiction formelle : l'opération est refusée avant toute fenêtre, tu ne peux même pas tenter). Consultation seule : la modification des droits est un geste humain en fenêtre, jamais accessible à l'agent.", obj(map[string]any{"cloud": strProp("connexion (vide = défaut)"), "path": strProp("chemin (défaut : racine)")}),
			func(a map[string]any) (any, error) {
				p := argStr(a, "path")
				if p == "" {
					p = "/"
				}
				return svc.CloudPolicy(argStr(a, "cloud"), p)
			}},
		{"cloud_list", "Liste le contenu d'un dossier cloud (dans le périmètre autorisé).", obj(map[string]any{"cloud": strProp("connexion (vide = défaut)"), "dir": strProp("dossier cloud")}, "dir"),
			func(a map[string]any) (any, error) { return svc.CloudList(argStr(a, "cloud"), argStr(a, "dir")) }},
		{"cloud_read", "Lit le contenu TEXTE d'un fichier cloud (ex. un document du CORPUS).", obj(map[string]any{"cloud": strProp("connexion (vide = défaut)"), "path": strProp("chemin du fichier")}, "path"),
			func(a map[string]any) (any, error) { return svc.CloudRead(argStr(a, "cloud"), argStr(a, "path")) }},
		{"cloud_download", "Télécharge un fichier cloud vers un chemin local du poste.", obj(map[string]any{"cloud": strProp("connexion (vide = défaut)"), "path": strProp("fichier cloud"), "local": strProp("destination locale")}, "path", "local"),
			func(a map[string]any) (any, error) {
				return ok(), svc.CloudDownload(argStr(a, "cloud"), argStr(a, "path"), argStr(a, "local"))
			}},
		{"cloud_mkdir", "Crée un dossier dans le cloud (dans le périmètre autorisé). PIN selon la connexion.", obj(map[string]any{"cloud": strProp("connexion (vide = défaut)"), "path": strProp("dossier à créer")}, "path"),
			func(a map[string]any) (any, error) {
				return ok(), svc.CloudMkdir(argStr(a, "cloud"), argStr(a, "path"))
			}},
		{"cloud_write", "Écrit/remplace un fichier cloud à partir d'un contenu texte (ex. déposer un résumé .md). PIN selon la connexion.", obj(map[string]any{"cloud": strProp("connexion (vide = défaut)"), "path": strProp("chemin du fichier"), "content": strProp("contenu texte")}, "path", "content"),
			func(a map[string]any) (any, error) {
				return ok(), svc.CloudWrite(argStr(a, "cloud"), argStr(a, "path"), argStr(a, "content"))
			}},
		{"cloud_upload", "Envoie un fichier LOCAL du poste vers un dossier cloud (dans le périmètre autorisé). PIN selon la connexion.", obj(map[string]any{"cloud": strProp("connexion (vide = défaut)"), "local": strProp("fichier local source"), "dir": strProp("dossier cloud de destination")}, "local", "dir"),
			func(a map[string]any) (any, error) {
				return ok(), svc.CloudUpload(argStr(a, "cloud"), argStr(a, "local"), argStr(a, "dir"))
			}},
		{"cloud_delete", "Supprime un fichier ou un dossier cloud (dans le périmètre autorisé). PIN requis par défaut.", obj(map[string]any{"cloud": strProp("connexion (vide = défaut)"), "path": strProp("chemin à supprimer")}, "path"),
			func(a map[string]any) (any, error) {
				return ok(), svc.CloudDelete(argStr(a, "cloud"), argStr(a, "path"))
			}},

		// --- Dépôts WebDAV : publication de fichiers (v1.22) ---
		// Dépôts WebDAV de publication (maquettes HTML autonomes, arbre d'un spoke). Parcourir/planifier =
		// lecture ; déposer = écriture → PIN TOUJOURS (publication en ligne). Jamais de suppression
		// distante. La configuration des connexions reste à l'humain (fenêtre/CLI).
		// NB : les identifiants d'outils restent préfixés sftp_ (compat), mais le transport est WebDAV/443.
		{"sftp_connections", "Liste les dépôts WebDAV configurés (noms/hôtes, aucun secret).", obj(map[string]any{}),
			func(a map[string]any) (any, error) { return svc.SFTPConns() }},
		{"sftp_mapping", "MAPPING de l'environnement de travail d'un dépôt WebDAV : les dossiers accessibles et, pour chacun, le dépôt git lié (source de vérité = le serveur, ex. lab.apcom). Chaque dossier porte son git_url/git_ref et, si le dépôt appartient à une instance SituLab connue, known_instance (clone privé possible via son jeton). Utilise-le pour savoir quel dossier publier depuis quel dépôt git, puis sftp_plan/sftp_deposit avec source=git, path=git_url, ref=git_ref, remote_dir=dir.", obj(map[string]any{"conn": strProp("dépôt WebDAV (vide = défaut)")}),
			func(a map[string]any) (any, error) { return svc.SFTPGitMapping(argStr(a, "conn")) }},
		{"sftp_ls", "Liste un dossier distant d'un dépôt WebDAV, avec la TAILLE et la DATE de chaque fichier (pour comparer à ta source avant de déposer).", obj(map[string]any{"conn": strProp("dépôt WebDAV (vide = défaut)"), "dir": strProp("dossier distant (défaut : racine)")}),
			func(a map[string]any) (any, error) {
				dir := argStr(a, "dir")
				if dir == "" {
					dir = "/"
				}
				return svc.SFTPList(argStr(a, "conn"), dir)
			}},
		{"sftp_plan", "SIMULE un dépôt (dry-run) : annonce les fichiers créés / écrasés / ignorés avec les dates, SANS rien écrire. source=files (dossier local) ou git (dépôt local déjà cloné, ou URL publique) ; ref = branche/tag/commit pour git ; on_exist = newer (défaut) | overwrite | skip.", obj(map[string]any{"conn": strProp("dépôt WebDAV (vide = défaut)"), "remote_dir": strProp("dossier distant de destination"), "source": strProp("files | git"), "path": strProp("dossier local, dépôt git local ou URL"), "ref": strProp("ref git (défaut HEAD)"), "on_exist": strProp("newer | overwrite | skip")}, "remote_dir", "source", "path"),
			func(a map[string]any) (any, error) {
				return svc.SFTPPlan(argStr(a, "conn"), argStr(a, "remote_dir"), argStr(a, "source"), argStr(a, "path"), argStr(a, "ref"), argStr(a, "on_exist"))
			}},
		{"sftp_deposit", "DÉPOSE des fichiers sur le serveur (publication en ligne). Le PIN dépend de la POLITIQUE du dépôt (Réglages ▸ Connexions WebDAV) : « sans PIN » = tu publies en autonomie ; « PIN » = tu prépares, l'humain débloque ; « interdit » = refusé. Ne supprime JAMAIS les fichiers distants absents de la source. source=files|git, ref, on_exist comme sftp_plan. Lance d'abord sftp_plan pour montrer l'effet.", obj(map[string]any{"conn": strProp("dépôt WebDAV (vide = défaut)"), "remote_dir": strProp("dossier distant de destination"), "source": strProp("files | git"), "path": strProp("dossier local, dépôt git local ou URL"), "ref": strProp("ref git (défaut HEAD)"), "on_exist": strProp("newer | overwrite | skip")}, "remote_dir", "source", "path"),
			func(a map[string]any) (any, error) {
				return svc.SFTPDeposit(argStr(a, "conn"), argStr(a, "remote_dir"), argStr(a, "source"), argStr(a, "path"), argStr(a, "ref"), argStr(a, "on_exist"))
			}},
		{"sftp_versions", "Liste les VERSIONS de maquette connues de lab pour un projet (slug) : ref, libellé, date, et la version courante. Lecture (réconciliation).", obj(map[string]any{"conn": strProp("dépôt WebDAV (vide = défaut)"), "slug": strProp("identifiant du projet (lab.apcom)")}, "slug"),
			func(a map[string]any) (any, error) { return svc.SFTPVersions(argStr(a, "conn"), argStr(a, "slug")) }},
		{"sftp_plan_version", "SIMULE la publication d'une version de maquette (dry-run) : résout la réf (tag/commit), calcule le <ref> et le dossier .versions/<ref>, SANS rien écrire ni enregistrer. slug = projet ; ref = tag/branche/commit (défaut : la réf liée au projet).", obj(map[string]any{"conn": strProp("dépôt WebDAV (vide = défaut)"), "slug": strProp("identifiant du projet (lab.apcom)"), "ref": strProp("tag/branche/commit (défaut : réf liée)")}, "slug"),
			func(a map[string]any) (any, error) {
				return svc.SFTPPlanVersion(argStr(a, "conn"), argStr(a, "slug"), argStr(a, "ref"))
			}},
		{"sftp_publish_version", "PUBLIE une version de maquette : dépose l'arborescence du commit dans .versions/<ref>/ puis l'enregistre auprès de lab. Le PIN dépend de la POLITIQUE du dépôt (comme sftp_deposit). Lance d'abord sftp_plan_version. slug = projet ; ref = tag/branche/commit (défaut : la réf liée).", obj(map[string]any{"conn": strProp("dépôt WebDAV (vide = défaut)"), "slug": strProp("identifiant du projet (lab.apcom)"), "ref": strProp("tag/branche/commit (défaut : réf liée)")}, "slug"),
			func(a map[string]any) (any, error) {
				return svc.SFTPPublishVersion(argStr(a, "conn"), argStr(a, "slug"), argStr(a, "ref"))
			}},

		// --- Diffusion vers domaine externe (contrat lab.apcom 1.2.1, 1.22.19) ---
		// lab publie la maquette d'un projet par SFTP vers son DOMAINE (ex. situememoring → situememoring.com).
		// SituLab pousse/consulte la CONFIG d'accès ; le déclenchement de la publication reste côté lab (un
		// endpoint de publication par API est prévu en 1.2.2). Le secret est scellé côté serveur, jamais relu.
		{"sftp_diffusions", "DIGEST des diffusions d'un dépôt WebDAV : les projets qui ont une diffusion configurée vers un domaine externe, avec slug, domaine et statut (jamais | a_jour | en_attente). Lecture.", obj(map[string]any{"conn": strProp("dépôt WebDAV (vide = défaut)")}),
			func(a map[string]any) (any, error) { return svc.SFTPDiffusionDigest(argStr(a, "conn")) }},
		{"sftp_diffusion", "Config détaillée de diffusion d'un projet (slug) + journal des publications : domaine, sftp{host,port,user,auth}, remote_path, secret_set/passphrase_set (jamais le secret), statut, réf courante, dernière publication et historique. Lecture.", obj(map[string]any{"conn": strProp("dépôt WebDAV (vide = défaut)"), "slug": strProp("identifiant du projet (lab.apcom)")}, "slug"),
			func(a map[string]any) (any, error) {
				return svc.SFTPDiffusionProject(argStr(a, "conn"), argStr(a, "slug"))
			}},
		{"sftp_set_diffusion", "Enregistre/met à jour l'accès SFTP de diffusion d'un projet vers son domaine (le secret, s'il est fourni, est transmis UNE fois et scellé côté lab — jamais relu). MAJ partielle : omets secret pour conserver celui en place (on peut ne changer que remote_path, domain…). auth = password | key. Le déclenchement de la publication reste côté lab (pas encore par API). ÉCRITURE → le PIN dépend de la POLITIQUE du dépôt (comme sftp_deposit).", obj(map[string]any{"conn": strProp("dépôt WebDAV (vide = défaut)"), "slug": strProp("identifiant du projet (lab.apcom)"), "domain": strProp("domaine cible (sans schéma ni chemin)"), "sftp_host": strProp("hôte SFTP cible"), "sftp_port": intProp("port SFTP (défaut 22)"), "sftp_user": strProp("compte SFTP de déploiement"), "sftp_auth": strProp("password | key"), "secret": strProp("mot de passe ou clé privée ; omets pour conserver l'existant"), "passphrase": strProp("phrase de la clé privée (optionnel)"), "remote_path": strProp("docroot distant")}, "slug"),
			func(a map[string]any) (any, error) {
				cfg := core.SFTPDiffusionConfig{
					Domain: argStr(a, "domain"), Host: argStr(a, "sftp_host"), Port: argInt(a, "sftp_port"),
					User: argStr(a, "sftp_user"), Auth: argStr(a, "sftp_auth"), Secret: argStr(a, "secret"),
					Passphrase: argStr(a, "passphrase"), RemotePath: argStr(a, "remote_path"),
				}
				return svc.SFTPSetDiffusion(argStr(a, "conn"), argStr(a, "slug"), cfg)
			}},
		{"sftp_publish_diffusion", "DÉCLENCHE la publication de la maquette vers son domaine : lab exécute l'envoi SFTP (miroir du docroot — dépose + élague) et rend le bilan SYNCHRONE (uploaded/pruned). ref optionnel (défaut : version courante) ; by = libellé agent (optionnel). Pré-requis : la diffusion doit être configurée (sftp_set_diffusion). ÉCRITURE → le PIN dépend de la POLITIQUE du dépôt (comme sftp_deposit). Idempotent (republier = re-sync).", obj(map[string]any{"conn": strProp("dépôt WebDAV (vide = défaut)"), "slug": strProp("identifiant du projet (lab.apcom)"), "ref": strProp("version à publier (défaut : courante)"), "by": strProp("libellé de l'auteur du déploiement (optionnel)")}, "slug"),
			func(a map[string]any) (any, error) {
				return svc.SFTPPublishDiffusion(argStr(a, "conn"), argStr(a, "slug"), argStr(a, "ref"), argStr(a, "by"))
			}},

		// --- Retours clients de maquette (1.22.16) ---
		// La boucle : retours_scan → retours_list (lire texte + capture + page_path + version) →
		// retours_status(en_cours) → corriger la maquette (sftp_plan/deposit/publish_version) →
		// retours_reply(status=resolu). Les écritures suivent la POLITIQUE PIN du dépôt WebDAV.
		{"retours_scan", "DIGEST des retours clients d'un dépôt WebDAV : pour chaque projet, slug, nom et compteurs par statut (total/nouveau/en_cours/resolu/abandonne/ouverts). Point de départ : scanne pour repérer les projets avec des retours ouverts (counts.ouverts>0).", obj(map[string]any{"conn": strProp("dépôt WebDAV (vide = défaut)")}),
			func(a map[string]any) (any, error) { return svc.RetoursDigest(argStr(a, "conn")) }},
		{"retours_badge", "Total agrégé des retours « nouveau »/ouverts sur TOUS les dépôts WebDAV (la charge maquette en cours).", obj(map[string]any{}),
			func(a map[string]any) (any, error) { return svc.RetoursBadge() }},
		{"retours_list", "Fils de retour d'un projet (slug), filtrables par statut et par date (since, ISO 8601). Chaque fil porte son id, sa page_path (quel écran), sa version_ref/version_tag (quelle version visée), son statut, son auteur et ses messages (dont l'URL d'une éventuelle capture). Si has_annotation, le champ annotation porte un TRACÉ vectoriel à main levée du client (strokes = traits { c: couleur #rrggbb, p: points [x,y] normalisés [0,1] }, origine haut-gauche du document w×h px) qui désigne la ZONE visée : dérives-en une bbox (min/max des points). Lecture.", obj(map[string]any{"conn": strProp("dépôt WebDAV (vide = défaut)"), "slug": strProp("identifiant du projet (lab.apcom)"), "status": strProp("nouveau | en_cours | resolu | abandonne"), "since": strProp("date ISO 8601 (optionnel)")}, "slug"),
			func(a map[string]any) (any, error) {
				return svc.RetoursThreads(argStr(a, "conn"), argStr(a, "slug"), argStr(a, "status"), argStr(a, "since"))
			}},
		{"retours_thread", "Un fil de retour complet, par identifiant (tous ses messages, son ancrage page/version). Si has_annotation, annotation porte le tracé vectoriel du client (strokes = traits {c,p} normalisés [0,1], w×h px, origine haut-gauche) désignant la zone visée — combine-le à page_path + version pour situer la correction. Le fil porte aussi versions[] (versions impliquées : is_origin = création, is_current = courante) et chaque message son version_ref/version_tag. Lecture.", obj(map[string]any{"conn": strProp("dépôt WebDAV (vide = défaut)"), "id": strProp("identifiant du fil")}, "id"),
			func(a map[string]any) (any, error) { return svc.RetourThread(argStr(a, "conn"), argStr(a, "id")) }},
		{"retours_chain", "Chaîne de CONTEXTE d'un projet WebDAV (slug) : le dossier en ligne → son dépôt git → le SPOKE RÉFÉRENT et son fichier de lancement (spoke_run), plus le guide agent de la plateforme lab (lab_agent_doc : <origine>/docs/agent.md, à lire pour se contextualiser). Sers-t'en pour savoir quel spoke OUVRIR avant de corriger une maquette. Lecture.", obj(map[string]any{"conn": strProp("dépôt WebDAV (vide = défaut)"), "slug": strProp("identifiant du projet (lab.apcom)")}, "slug"),
			func(a map[string]any) (any, error) { return svc.WebDAVChain(argStr(a, "conn"), argStr(a, "slug")) }},
		{"retours_status", "CHANGE le statut d'un fil (nouveau | en_cours | en_attente | resolu | abandonne) — ex. en_cours pour prendre en charge, en_attente pour suspendre. Écriture : le PIN dépend de la POLITIQUE du dépôt (comme sftp_deposit). author optionnel (ex. « Agent Concordance »).", obj(map[string]any{"conn": strProp("dépôt WebDAV (vide = défaut)"), "id": strProp("identifiant du fil"), "status": strProp("nouveau | en_cours | en_attente | resolu | abandonne"), "author": strProp("auteur affiché (optionnel)")}, "id", "status"),
			func(a map[string]any) (any, error) {
				return svc.RetourSetStatus(argStr(a, "conn"), argStr(a, "id"), argStr(a, "status"), argStr(a, "author"))
			}},
		{"retours_reply", "RÉPOND à un fil (commentaire dev, lié à la correction). status optionnel pour clore/suspendre en répondant (nouveau | en_cours | en_attente | resolu | abandonne). version optionnelle : la réf de version SUR LAQUELLE tu as traité — renseigne-la quand tu publies/travailles sur une version précise (elle alimente les versions du fil). Écriture : le PIN dépend de la POLITIQUE du dépôt. body ≤ 8000 caractères ; author optionnel.", obj(map[string]any{"conn": strProp("dépôt WebDAV (vide = défaut)"), "id": strProp("identifiant du fil"), "body": strProp("commentaire dev"), "status": strProp("nouveau | en_cours | en_attente | resolu | abandonne (optionnel)"), "version": strProp("réf de version traitée (optionnel, [A-Za-z0-9._-] ≤64)"), "author": strProp("auteur affiché (optionnel)")}, "id", "body"),
			func(a map[string]any) (any, error) {
				return svc.RetourReply(argStr(a, "conn"), argStr(a, "id"), argStr(a, "body"), argStr(a, "status"), argStr(a, "author"), argStr(a, "version"))
			}},

		// --- Passerelle DONNÉES médiée (lab.apcom 2.0, 1.24) ---
		// Un projet « logiciel » a un backend de données dédié derrière lab. Tu n'en as JAMAIS la clé :
		// SituLab relaie tes appels avec SA clé nominative, cloisonné par projet. Commence TOUJOURS par
		// labdata_agent (agent.md = ta source de vérité : DATA_API, modèle, FIELD_TYPES, règles d'accès).
		// Lectures sans PIN ; écritures (create/update/delete) → PIN selon la POLITIQUE du dépôt WebDAV.
		{"labdata_agent", "Sert agent.md du projet (slug) : TA SOURCE DE VÉRITÉ. Décrit META/TRANSPORT/STACK/DATA_API/FIELD_TYPES/ACCESS_RULES/DATA_MODEL/METHOD, régénéré par lab au fil du modèle. Lis-le AVANT toute opération de données ; ne le réécris pas. Lecture.", obj(map[string]any{"conn": strProp("dépôt WebDAV (vide = défaut)"), "slug": strProp("identifiant du projet (lab.apcom)")}, "slug"),
			func(a map[string]any) (any, error) { return svc.LabdataAgentDoc(argStr(a, "conn"), argStr(a, "slug")) }},
		{"labdata_health", "Sonde le backend de données du projet (slug) : disponible, ou en cours de démarrage (lab le démarre à la volée — réessaie alors). Lecture.", obj(map[string]any{"conn": strProp("dépôt WebDAV (vide = défaut)"), "slug": strProp("identifiant du projet")}, "slug"),
			func(a map[string]any) (any, error) { return svc.LabdataHealth(argStr(a, "conn"), argStr(a, "slug")) }},
		{"labdata_list", "Liste les enregistrements d'une collection (page PocketBase : page/perPage/totalItems/totalPages/items[]). filter et sort = requête PocketBase standard (voir agent.md pour le modèle). Lecture.", obj(map[string]any{"conn": strProp("dépôt WebDAV (vide = défaut)"), "slug": strProp("identifiant du projet"), "coll": strProp("nom de la collection"), "page": intProp("numéro de page (optionnel)"), "per_page": intProp("taille de page (optionnel)"), "filter": strProp("filtre PocketBase (optionnel)"), "sort": strProp("tri PocketBase (optionnel)")}, "slug", "coll"),
			func(a map[string]any) (any, error) {
				return svc.LabdataList(argStr(a, "conn"), argStr(a, "slug"), argStr(a, "coll"), argInt(a, "page"), argInt(a, "per_page"), argStr(a, "filter"), argStr(a, "sort"))
			}},
		{"labdata_get", "Récupère un enregistrement par identifiant (champs bruts). Lecture.", obj(map[string]any{"conn": strProp("dépôt WebDAV (vide = défaut)"), "slug": strProp("identifiant du projet"), "coll": strProp("nom de la collection"), "id": strProp("identifiant de l'enregistrement")}, "slug", "coll", "id"),
			func(a map[string]any) (any, error) {
				return svc.LabdataGet(argStr(a, "conn"), argStr(a, "slug"), argStr(a, "coll"), argStr(a, "id"))
			}},
		{"labdata_create", "CRÉE un enregistrement dans une collection. data = objet des champs (conforme à capabilities/agent.md) ; files = parts fichier optionnelles [{field,path}] (path = chemin LOCAL lu par SituLab). Écriture : PIN selon la POLITIQUE du dépôt. Attribuée à ton membre côté lab.", obj(map[string]any{"conn": strProp("dépôt WebDAV (vide = défaut)"), "slug": strProp("identifiant du projet"), "coll": strProp("nom de la collection"), "data": objProp("objet JSON des champs texte"), "files": labdataFilesProp()}, "slug", "coll"),
			func(a map[string]any) (any, error) {
				if files := argFiles(a, "files"); len(files) > 0 {
					return svc.LabdataCreateFiles(argStr(a, "conn"), argStr(a, "slug"), argStr(a, "coll"), argJSON(a, "data"), files)
				}
				return svc.LabdataCreate(argStr(a, "conn"), argStr(a, "slug"), argStr(a, "coll"), argJSON(a, "data"))
			}},
		{"labdata_update", "MET À JOUR un enregistrement (champs fournis seulement). data = champs à modifier ; files = parts fichier optionnelles [{field,path}]. Écriture : PIN selon la POLITIQUE du dépôt. Attribuée à ton membre côté lab.", obj(map[string]any{"conn": strProp("dépôt WebDAV (vide = défaut)"), "slug": strProp("identifiant du projet"), "coll": strProp("nom de la collection"), "id": strProp("identifiant de l'enregistrement"), "data": objProp("objet JSON des champs à modifier"), "files": labdataFilesProp()}, "slug", "coll", "id"),
			func(a map[string]any) (any, error) {
				if files := argFiles(a, "files"); len(files) > 0 {
					return svc.LabdataUpdateFiles(argStr(a, "conn"), argStr(a, "slug"), argStr(a, "coll"), argStr(a, "id"), argJSON(a, "data"), files)
				}
				return svc.LabdataUpdate(argStr(a, "conn"), argStr(a, "slug"), argStr(a, "coll"), argStr(a, "id"), argJSON(a, "data"))
			}},
		{"labdata_delete", "SUPPRIME un enregistrement par identifiant. Écriture : PIN selon la POLITIQUE du dépôt. Attribuée à ton membre côté lab.", obj(map[string]any{"conn": strProp("dépôt WebDAV (vide = défaut)"), "slug": strProp("identifiant du projet"), "coll": strProp("nom de la collection"), "id": strProp("identifiant de l'enregistrement")}, "slug", "coll", "id"),
			func(a map[string]any) (any, error) {
				return svc.LabdataDelete(argStr(a, "conn"), argStr(a, "slug"), argStr(a, "coll"), argStr(a, "id"))
			}},
		// Companion lab 2.1 (1.24.1) : cadrage (capabilities), boucle schéma agent→humain, fichiers.
		{"labdata_capabilities", "Manifeste de CAPACITÉS du projet (slug) : collections+champs, tiers d'accès, auth utilisateur, runtime front, limites, types, forme d'erreurs. Lis-le pour CADRER ce que le BaaS permet AVANT de proposer ou coder. Lecture.", obj(map[string]any{"conn": strProp("dépôt WebDAV (vide = défaut)"), "slug": strProp("identifiant du projet")}, "slug"),
			func(a map[string]any) (any, error) {
				return svc.LabdataCapabilities(argStr(a, "conn"), argStr(a, "slug"))
			}},
		{"labdata_schema_request", "PROPOSE un changement de schéma — tu ne l'écris JAMAIS toi-même : un HUMAIN approuve côté lab. data = { \"changes\": [ {op: create_collection|add_field|set_access|enable_auth_user, …} ] }. Écriture : PIN selon la POLITIQUE du dépôt.", obj(map[string]any{"conn": strProp("dépôt WebDAV (vide = défaut)"), "slug": strProp("identifiant du projet"), "data": objProp("objet JSON de la demande { changes:[…] }")}, "slug", "data"),
			func(a map[string]any) (any, error) {
				return svc.LabdataSchemaRequest(argStr(a, "conn"), argStr(a, "slug"), argJSON(a, "data"))
			}},
		{"labdata_schema_status", "Suit l'avancement d'une demande de schéma (pending/applied/rejected/error ; pas d'« approved » — l'approbation humaine applique directement). Constate aussi l'application via schema_rev dans capabilities. Lecture.", obj(map[string]any{"conn": strProp("dépôt WebDAV (vide = défaut)"), "slug": strProp("identifiant du projet"), "id": strProp("identifiant de la demande")}, "slug", "id"),
			func(a map[string]any) (any, error) {
				return svc.LabdataSchemaStatus(argStr(a, "conn"), argStr(a, "slug"), argStr(a, "id"))
			}},
		{"labdata_file", "Récupère un FICHIER d'un champ fichier d'un enregistrement et l'ÉCRIT SUR DISQUE (out = chemin local requis : le binaire ne transite pas par l'outil). filename = le nom stocké dans le champ fichier. Lecture.", obj(map[string]any{"conn": strProp("dépôt WebDAV (vide = défaut)"), "slug": strProp("identifiant du projet"), "coll": strProp("nom de la collection"), "id": strProp("identifiant de l'enregistrement"), "filename": strProp("nom du fichier (lu dans le champ fichier)"), "out": strProp("chemin local de sauvegarde (requis)")}, "slug", "coll", "id", "filename", "out"),
			func(a map[string]any) (any, error) {
				return svc.LabdataFileGet(argStr(a, "conn"), argStr(a, "slug"), argStr(a, "coll"), argStr(a, "id"), argStr(a, "filename"), argStr(a, "out"))
			}},

		// Surface FICHIER du companion lab (2.1, 1.24.3) : arborescence SERVIE d'un projet (maquette publiée),
		// distincte des DONNÉES (collections). Lectures = classe Lecture (sans PIN par défaut) ; écritures =
		// classes Publication / Réorganisation / Suppression (PIN selon la politique du dépôt). .versions/ est
		// réservé au flux de versions (refusé ici en écriture).
		{"lab_manifest", "Inventaire d'un dossier SERVI du projet (chemin, taille, ETag, et sha256 si hash=true) SANS rapatrier les octets : compare l'état publié à l'attendu. Présente if_none_match (ETag connu) pour un 304 « inchangé » (économie). Lecture.", obj(map[string]any{"conn": strProp("dépôt WebDAV (vide = défaut)"), "slug": strProp("identifiant du projet"), "path": strProp("sous-dossier (vide = racine du projet)"), "hash": boolProp("demander les empreintes sha256 (plus coûteux)"), "if_none_match": strProp("ETag déjà connu : 304 si rien n'a bougé")}, "slug"),
			func(a map[string]any) (any, error) {
				return svc.LabManifest(argStr(a, "conn"), argStr(a, "slug"), argStr(a, "path"), argBool(a, "hash", false), argStr(a, "if_none_match"))
			}},
		{"lab_file_read", "Lit un fichier SERVI du projet. Par défaut renvoie le TEXTE dans content (prévu pour HTML/CSS/JS/MD) ; pour un binaire, donne out = chemin local et le fichier est écrit sur disque (SavedTo). if_none_match pour un 304 (cache). Lecture.", obj(map[string]any{"conn": strProp("dépôt WebDAV (vide = défaut)"), "slug": strProp("identifiant du projet"), "path": strProp("chemin du fichier servi"), "if_none_match": strProp("ETag déjà connu : 304 si inchangé"), "out": strProp("écrire les octets ici (binaire) au lieu de renvoyer le texte")}, "slug", "path"),
			func(a map[string]any) (any, error) {
				return svc.LabFileRead(argStr(a, "conn"), argStr(a, "slug"), argStr(a, "path"), argStr(a, "if_none_match"), argStr(a, "out"))
			}},
		{"lab_file_write", "PUBLIE un fichier vers un chemin servi du projet. Le contenu vient d'un fichier LOCAL (file = chemin local, lu par SituLab, jamais remis à l'agent). if_match = ETag attendu de la cible (refuse 412 si elle a bougé) ; on_exist = overwrite|skip|fail. Plafond 25 Mio. .versions/ refusé. Écriture : PIN selon la POLITIQUE du dépôt.", obj(map[string]any{"conn": strProp("dépôt WebDAV (vide = défaut)"), "slug": strProp("identifiant du projet"), "path": strProp("chemin de destination servi"), "file": strProp("fichier LOCAL source (chemin)"), "if_match": strProp("ETag attendu de la cible (anti-écrasement)"), "on_exist": strProp("cible existante : overwrite|skip|fail")}, "slug", "path", "file"),
			func(a map[string]any) (any, error) {
				return svc.LabFilePut(argStr(a, "conn"), argStr(a, "slug"), argStr(a, "path"), argStr(a, "file"), argStr(a, "if_match"), argStr(a, "on_exist"))
			}},
		{"lab_file_move", "DÉPLACE ou RENOMME un fichier ou dossier servi du projet (from → to). if_match = ETag attendu de la source ; on_exist = overwrite|skip|fail. .versions/ refusé des deux côtés. Écriture : PIN selon la POLITIQUE du dépôt (classe Réorganisation).", obj(map[string]any{"conn": strProp("dépôt WebDAV (vide = défaut)"), "slug": strProp("identifiant du projet"), "from": strProp("chemin source"), "to": strProp("chemin cible"), "if_match": strProp("ETag attendu de la source"), "on_exist": strProp("cible existante : overwrite|skip|fail")}, "slug", "from", "to"),
			func(a map[string]any) (any, error) {
				return svc.LabFileMove(argStr(a, "conn"), argStr(a, "slug"), argStr(a, "from"), argStr(a, "to"), argStr(a, "if_match"), argStr(a, "on_exist"))
			}},
		{"lab_file_delete", "SUPPRIME un fichier ou dossier servi du projet. Réservé au propriétaire du dépôt côté lab (403 sinon). .versions/ refusé. Écriture : PIN selon la POLITIQUE du dépôt (classe Suppression).", obj(map[string]any{"conn": strProp("dépôt WebDAV (vide = défaut)"), "slug": strProp("identifiant du projet"), "path": strProp("chemin du fichier/dossier servi")}, "slug", "path"),
			func(a map[string]any) (any, error) {
				return svc.LabFileDelete(argStr(a, "conn"), argStr(a, "slug"), argStr(a, "path"))
			}},

		// --- Sauvegardes git → cloud (v1.10) ---
		{"backup_list", "Liste les plans de sauvegarde git → cloud.", obj(map[string]any{}),
			func(a map[string]any) (any, error) { return svc.Backups() }},
		{"backup_run", "Exécute un plan de sauvegarde (un ou plusieurs dépôts → cloud). Sans PIN : routine additive.", obj(map[string]any{"name": strProp("nom du plan")}, "name"),
			func(a map[string]any) (any, error) { return svc.RunBackup(argStr(a, "name")) }},

		// --- KERNEL : la mémoire, lisible (v1.11) ---
		// Lecture + gestes mémoire. La DÉSIGNATION (quel dépôt est le KERNEL) reste réservée à l'humain
		// en fenêtre — volontairement hors de la surface agent.
		{"kernel_list", "Liste les KERNEL (dépôts-mémoire) désignés ; l'actif est marqué.", obj(map[string]any{}),
			func(a map[string]any) (any, error) { return svc.Kernels() }},
		{"kernel_status", "État lisible de la mémoire (à jour / notes à envoyer / notes à récupérer). Nom vide = KERNEL actif.", obj(map[string]any{"name": strProp("nom du KERNEL (vide = actif)")}),
			func(a map[string]any) (any, error) { return svc.KernelStatus(argStr(a, "name")) }},
		{"kernel_contents", "Carte du contenu du KERNEL : dossiers/dépôts qu'il englobe. Nom vide = KERNEL actif.", obj(map[string]any{"name": strProp("nom du KERNEL (vide = actif)")}),
			func(a map[string]any) (any, error) { return svc.KernelContents(argStr(a, "name")) }},
		{"kernel_pull", "Récupère les dernières notes du KERNEL (fast-forward). Nom vide = KERNEL actif.", obj(map[string]any{"name": strProp("nom du KERNEL (vide = actif)")}),
			func(a map[string]any) (any, error) {
				out, err := svc.KernelPull(argStr(a, "name"))
				if err != nil {
					return nil, err
				}
				return toolText(out), nil
			}},
		{"kernel_save", "Enregistre vos notes dans le KERNEL (récupérer → enregistrer → envoyer). PIN sur le poste. Nom vide = actif.", obj(map[string]any{"name": strProp("nom du KERNEL (vide = actif)"), "message": strProp("libellé de l'enregistrement (sinon daté)")}),
			func(a map[string]any) (any, error) { return svc.KernelSave(argStr(a, "name"), argStr(a, "message")) }},
		{"kernel_open", "Fichier d'OUVERTURE du KERNEL pour l'IA : à lire en premier pour « ouvrir » la mémoire. Renvoie run_file (relatif) et run_abs (absolu, prêt à lire). Nom vide = KERNEL actif. L'humain définit ce fichier en fenêtre.", obj(map[string]any{"name": strProp("nom du KERNEL (vide = actif)")}),
			func(a map[string]any) (any, error) {
				ks, err := svc.Kernels()
				if err != nil {
					return nil, err
				}
				name := argStr(a, "name")
				for i := range ks {
					if (name == "" && ks[i].Active) || (name != "" && strings.EqualFold(ks[i].Name, name)) {
						return runOpenInfo{Name: ks[i].Name, LocalPath: ks[i].LocalPath, RunFile: ks[i].RunFile, RunAbs: runAbs(ks[i].LocalPath, ks[i].RunFile)}, nil
					}
				}
				if name == "" && len(ks) > 0 {
					return runOpenInfo{Name: ks[0].Name, LocalPath: ks[0].LocalPath, RunFile: ks[0].RunFile, RunAbs: runAbs(ks[0].LocalPath, ks[0].RunFile)}, nil
				}
				return nil, fmt.Errorf("aucun KERNEL désigné")
			}},

		// --- SPOKES : projections de mission (v1.11) ---
		{"spoke_list", "Liste les spokes (projections de mission) et leur KERNEL parent.", obj(map[string]any{}),
			func(a map[string]any) (any, error) { return svc.Spokes() }},
		{"spoke_status", "État lisible d'un spoke (à jour / à envoyer / à récupérer).", obj(map[string]any{"name": strProp("nom du spoke")}, "name"),
			func(a map[string]any) (any, error) { return svc.SpokeStatus(argStr(a, "name")) }},
		{"spoke_contents", "Carte du contenu d'un spoke (dossiers/dépôts qu'il englobe).", obj(map[string]any{"name": strProp("nom du spoke")}, "name"),
			func(a map[string]any) (any, error) { return svc.SpokeContents(argStr(a, "name")) }},
		{"spoke_pull", "Récupère les dernières nouveautés d'un spoke (fast-forward).", obj(map[string]any{"name": strProp("nom du spoke")}, "name"),
			func(a map[string]any) (any, error) {
				out, err := svc.SpokePull(argStr(a, "name"))
				if err != nil {
					return nil, err
				}
				return toolText(out), nil
			}},
		{"spoke_save", "Enregistre et envoie le travail d'un spoke (récupérer → enregistrer → envoyer). PIN sur le poste.", obj(map[string]any{"name": strProp("nom du spoke"), "message": strProp("libellé (sinon daté)")}, "name"),
			func(a map[string]any) (any, error) { return svc.SpokeSave(argStr(a, "name"), argStr(a, "message")) }},
		{"spoke_open", "Fichier RUN du spoke pour l'IA (à lire en premier). Renvoie run_file (relatif) + run_abs (absolu).", obj(map[string]any{"name": strProp("nom du spoke")}, "name"),
			func(a map[string]any) (any, error) {
				sp, err := svc.Spokes()
				if err != nil {
					return nil, err
				}
				name := argStr(a, "name")
				for _, s := range sp {
					if strings.EqualFold(s.Name, name) {
						return runOpenInfo{Name: s.Name, LocalPath: s.LocalPath, RunFile: s.RunFile, RunAbs: runAbs(s.LocalPath, s.RunFile), Kernel: s.Kernel}, nil
					}
				}
				return nil, fmt.Errorf("spoke « %s » introuvable", name)
			}},

		// --- CARTE pour l'IA : la couche de classement SituLab (v1.11) ---
		{"situlab_map", "Carte des dépôts : pour chaque dépôt appairé, son rôle (KERNEL/spoke/normal), ses tags projet, le clone LOCAL, le dépôt ATELIER et le nombre de VITRINES, la correspondance CORPUS↔dépôt (champ corpus : dossiers/fichiers de clouds souverains reliés, chacun avec son état d'accès IA actif/partiel/inactif, filtrés par ton périmètre), ET les PUBLICATIONS WebDAV (champ webdav : où l'arbre de l'atelier est déposé en ligne — connexion, dossier, dernière publication). INTERRELATIONS dépôt↔spoke↔KERNEL (résolues dans les deux sens) : sur un dépôt normal, spoke_ref = son spoke référent et spoke_ref_kernel = le KERNEL de ce spoke (chaîne dépôt→spoke→KERNEL) ; sur un spoke, spoke_kernel = son KERNEL parent et referenced_by[] = les dépôts dont il est le spoke référent ; sur un KERNEL, spokes[] = les spokes qui lui sont rattachés. La mémoire situative d'un projet tient dans son git, ses fichiers cloud reliés et ce qu'il publie en ligne. Le lien local↔atelier est l'origin (exact) ; la vitrine est une PRODUCTION séparée reliée par promotion ; une publication WebDAV rend des fichiers (ex. une maquette) disponibles en ligne via lab.apcom. Point d'entrée pour comprendre l'organisation du poste.", obj(map[string]any{}),
			func(a map[string]any) (any, error) {
				rows, err := svc.ProjectsLight()
				if err != nil {
					return nil, err
				}
				if links, lerr := svc.SFTPGitLinks(); lerr == nil {
					core.AttachWebDAVPublications(rows, links)
				}
				return rows, nil
			}},

		// --- Journal local des opérations (1.20) ---
		{"journal_read", "Lit le JOURNAL LOCAL des opérations SituLab (récentes d'abord) : quoi, quand, surface (cli/mcp/fenêtre), succès ou échec, erreur épurée, durée. Sert à comprendre ce qui a été fait et pourquoi un geste best-effort (sauvegarde, attestation…) a échoué. Lecture seule, aucun secret, rien n'est envoyé. limit (défaut 50) ; errors_only pour ne voir que les échecs.", obj(map[string]any{"limit": intProp("nombre d'entrées (défaut 50)"), "errors_only": boolProp("seulement les échecs")}),
			func(a map[string]any) (any, error) {
				lim := argInt(a, "limit")
				if lim == 0 {
					lim = 50
				}
				return svc.JournalRead(lim, argBool(a, "errors_only", false))
			}},
	}...)
}

// argStrSlice extrait un tableau de chaînes d'un argument JSON.
func argStrSlice(a map[string]any, k string) []string {
	raw, ok := a[k].([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(raw))
	for _, v := range raw {
		if s, ok := v.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

// argFiles extrait des parts fichier labdata : [{field, path}], path étant un chemin LOCAL lu par SituLab.
func argFiles(a map[string]any, k string) []daemon.FileArg {
	raw, ok := a[k].([]any)
	if !ok {
		return nil
	}
	out := make([]daemon.FileArg, 0, len(raw))
	for _, e := range raw {
		m, ok := e.(map[string]any)
		if !ok {
			continue
		}
		field, _ := m["field"].(string)
		p, _ := m["path"].(string)
		if strings.TrimSpace(field) != "" && strings.TrimSpace(p) != "" {
			out = append(out, daemon.FileArg{Field: field, Path: p})
		}
	}
	return out
}
