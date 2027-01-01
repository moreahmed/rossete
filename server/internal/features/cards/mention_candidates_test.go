package cards

import (
	"context"
	"fmt"
	"testing"

	"rossete/internal/features/accounts"
)

func TestMentionCandidatesBoundedPagesAndVisibility(t *testing.T) {
	f := newCardFixture(t)
	f.service.SetDocumentAccess(&stubDocumentAccess{read: map[string]bool{cardHiddenDocID: false, cardWritableDocID: true}})
	for i := 0; i < 260; i++ {
		card := Card{ID: fmt.Sprintf("30000000-0000-4000-8000-%012d", i), WorldID: cardWorldID, Name: "Alys", Aliases: []string{"Queen Alys"}, Status: CardStatusActive}
		if i == 0 {
			card.ParentDocumentID = testStringPtr(cardHiddenDocID)
		}
		if i == 1 {
			card.Status = CardStatusDeleted
		}
		if i == 2 {
			card.WorldID = cardOtherWorldID
		}
		f.repo.SeedCard(card)
	}
	actor := accounts.Principal{AccountID: cardEditorID, Status: accounts.StatusActive}
	first, err := f.service.MentionCandidates(context.Background(), actor, cardWorldID, "")
	if err != nil || len(first.Items) != 255 || first.NextID == "" {
		t.Fatalf("first items=%d cursor=%s err=%+v", len(first.Items), first.NextID, err)
	}
	second, err := f.service.MentionCandidates(context.Background(), actor, cardWorldID, first.NextID)
	if err != nil || len(second.Items) != 2 || second.NextID != "" {
		t.Fatalf("second=%+v err=%+v", second, err)
	}
	for _, card := range append(first.Items, second.Items...) {
		if card.ParentDocumentID != nil && *card.ParentDocumentID == cardHiddenDocID || card.WorldID != cardWorldID || card.Status != CardStatusActive {
			t.Fatalf("leaked card=%+v", card)
		}
	}
	outsider := accounts.Principal{AccountID: cardOutsiderID, Status: accounts.StatusActive}
	if _, err := f.service.MentionCandidates(context.Background(), outsider, cardWorldID, ""); err == nil {
		t.Fatal("outsider allowed")
	}
	f.service.SetDocumentAccess(&stubDocumentAccess{failed: true})
	if _, err := f.service.MentionCandidates(context.Background(), actor, cardWorldID, ""); err == nil || err.Status != 503 {
		t.Fatalf("dependency failure=%+v", err)
	}
}
