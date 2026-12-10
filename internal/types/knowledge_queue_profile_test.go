package types

import "testing"

func TestKnowledgeQueueDoesNotDrainOutstandingAgentMemory(t *testing.T) {
	t.Setenv("WEKNORA_DEPLOYMENT_PROFILE", "knowledge")
	if _, ok := QueueWeightsForPool(WorkerPoolEnrichment)[QueueMemory]; ok {
		t.Fatal("memory subscribed")
	}
	if _, ok := QueueWeightsForSharedPool()[QueueMemory]; ok {
		t.Fatal("shared memory subscribed")
	}
	if _, ok := QueueWeightsForPool(WorkerPoolWiki)[QueueWiki]; !ok {
		t.Fatal("wiki unsubscribed")
	}
	t.Setenv("WEKNORA_DEPLOYMENT_PROFILE", "full")
	if _, ok := QueueWeightsForPool(WorkerPoolEnrichment)[QueueMemory]; !ok {
		t.Fatal("full compatibility lost")
	}
}
