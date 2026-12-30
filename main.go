// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA

// SituLab — client Forgejo de bureau, l'utilitaire git pour tous.
//
// Un seul binaire, trois visages :
//   - sans argument  -> ouvre la fenêtre graphique (humain)
//   - avec commande  -> mode CLI (agent) ; voir docs/AGENTS.md
//   - lancé par le navigateur -> relais de l'extension SituLab (app_nav.go)
package main

import (
	"embed"
	"os"

	"situlab/cli"
	"situlab/internal/nav"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
)

// version est injectée au build (-ldflags "-X main.version=0.1").
var version = "1.26.2-dev"

//go:embed all:frontend/dist
var assets embed.FS

// agentsDoc : la documentation (agents IA + humains) embarquée, consultable dans l'app.
//
//go:embed docs/AGENTS.md
var agentsDoc string

// licenseText et noticeText : la licence Apache 2.0 et l'avis de droits, embarqués et
// consultables depuis l'app (Aide → À propos). Conserver ces fichiers à la racine.
//
//go:embed LICENSE
var licenseText string

//go:embed NOTICE
var noticeText string

func main() {
	// Appel du navigateur, pour l'extension SituLab : à reconnaître avant la CLI.
	if isHost, allowed := nav.HostCall(os.Args[1:]); isHost {
		os.Exit(nativeHost(allowed))
	}

	// Mode agent : toute invocation avec arguments passe par la CLI.
	if len(os.Args) > 1 {
		os.Exit(cli.Execute(version))
	}

	// Mode humain : fenêtre graphique native. On libère la console éventuellement
	// allouée par un double-clic pour ne pas laisser de fenêtre noire.
	releaseOwnConsole()
	app := NewApp()
	err := wails.Run(&options.App{
		Title:  "SituLab",
		Width:  1360,
		Height: 920,
		// Utilitaire résident (1.22.13) : barre de titre MAISON (frameless) pour que la MÊME fenêtre
		// morphe entre le popover « mini » (collé au picto) et la vue « plein ». MinWidth/MinHeight
		// descendent à la taille du popover (sinon WindowSetSize(mini) serait bridé). Démarrage CACHÉ :
		// la présentation (fenêtre ou tiroir) est décidée par presentInitial à domReady.
		Frameless:   true,
		StartHidden: true,
		MinWidth:    360,
		MinHeight:   480,
		AssetServer: &assetserver.Options{
			Assets: assets,
		},
		BackgroundColour: &options.RGBA{R: 248, G: 249, B: 251, A: 1},
		OnStartup:        app.startup,
		OnDomReady:       app.domReady,
		OnBeforeClose:    app.beforeClose,
		OnShutdown:       app.shutdown,
		Bind:             []interface{}{app},
		DragAndDrop: &options.DragAndDrop{
			EnableFileDrop: true, // glisser-déposer de fichiers (CORPUS) : chemins absolus fournis à Go
		},
		Windows: &windows.Options{
			WebviewIsTransparent: false,
			WindowIsTranslucent:  false,
		},
	})
	if err != nil {
		os.Exit(1)
	}
}
