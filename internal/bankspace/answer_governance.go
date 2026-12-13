package bankspace

import (
	"context"
	"slices"

	"github.com/Tencent/WeKnora/internal/types"
)

func (s *Service) applyAnswerGovernance(ctx context.Context, answers []*Answer, docs map[string]types.Knowledge, libs map[string]searchLibrary) error {
	db := s.db.WithContext(ctx)
	var kbIDs, docIDs []string
	for _, doc := range docs {
		if lib, ok := libs[doc.KnowledgeBaseID]; ok && lib.TenantID == doc.TenantID {
			kbIDs = append(kbIDs, lib.ID)
			docIDs = append(docIDs, doc.ID)
		}
	}
	configs, err := governanceFor(db, kbIDs)
	if err != nil {
		return err
	}
	var marks map[string]documentMark
	if len(configs) > 0 {
		marks, err = marksFor(db, docIDs)
		if err != nil {
			return err
		}
	}
	today := types.BankDay(s.now())
	for _, answer := range answers {
		cited := make(map[string]bool)
		for _, citation := range answer.Citations {
			cited[citation.DocumentID] = true
		}
		answer.Classification, answer.Unclassified, answer.Mixed, answer.PrintRestricted = "", false, false, false
		covered, highest := 0, -1
		for index, group := range [][]AnswerDocument{answer.Documents, answer.Retrieved} {
			for position := range group {
				source := &group[position]
				config, doc := configs[source.KBID], docs[source.ID]
				notice := s.noticeFor(config, doc, marks[source.ID], today)
				source.Classification = notice.Classification
				source.Overdue = notice.Review != nil && notice.Review.Overdue
				source.ValidThrough = doc.ValidThrough
				answer.Watermarked = answer.Watermarked || config.forceWatermark()
				answer.PrintRestricted = answer.PrintRestricted || config.blocksPrint(libs[source.KBID].Level)
				if index != 0 || !cited[source.ID] || source.Classification == nil {
					continue
				}
				covered++
				rank := slices.Index(s.labels, *source.Classification)
				answer.Unclassified = answer.Unclassified || rank < 0
				highest = max(highest, rank)
			}
		}
		answer.Mixed = covered > 0 && covered < len(cited)
		if highest >= 0 && (!answer.Unclassified || highest == len(s.labels)-1) {
			answer.Classification = s.labels[highest]
		}
	}
	return nil
}
