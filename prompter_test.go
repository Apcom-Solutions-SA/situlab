// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA

package main

import "testing"

// Une réponse tardive à une demande close ne doit pas valoir pour la suivante.
func TestDeliverOnlyToItsRequest(t *testing.T) {
	p := newGUIPrompter(t.Context())
	p.resp, p.seq = make(chan pinResp, 1), 2
	p.deliver(1, "", false)
	if len(p.resp) != 0 {
		t.Fatal("la réponse à la demande 1 a été reçue par la demande 2")
	}
	p.deliver(2, "123456", true)
	if r := <-p.resp; !r.ok || r.pin != "123456" {
		t.Errorf("réponse perdue : %+v", r)
	}
}
