package demo

import "github.com/google/uuid"

// demoNamespace is fixed forever so re-running the same dataset produces the
// same public identifiers. Do not change it: doing so would orphan rows that
// were seeded by an earlier version.
var demoNamespace = uuid.MustParse("1a8f6c7e-4f0b-5d2a-9c3e-7b1d2f4a6c8e")

func DemoID(datasetKey, entityType, entityKey string) uuid.UUID {
	return uuid.NewSHA1(demoNamespace, []byte(datasetKey+"\x00"+entityType+"\x00"+entityKey))
}
