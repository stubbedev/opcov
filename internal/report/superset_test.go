package report

import "testing"

const (
	maxParts    = 4
	errDropped  = "%s of %s: %s recorded it in one part and the merged report does not"
	errLostFile = "the merged report has no %s"
)

type recordedHit struct {
	path    SourcePath
	site    HitSite
	subject Subject
}

func recordedHits(report Report) map[recordedHit]bool {
	recorded := map[recordedHit]bool{}
	for path, file := range report.Files() {
		for site, hits := range file.sites() {
			for _, index := range hits.Indexes() {
				subject, _ := report.Header().Tests.Subject(index)
				recorded[recordedHit{path: path, site: site, subject: subject}] = true
			}
		}
	}
	return recorded
}

func TestAMergedReportRecordsEverythingEachOfItsPartsRecords(t *testing.T) {
	forSeeds(t, func(t *testing.T, g *generator) {
		u := g.universe()
		parts := make([]Report, g.between(1, maxParts+1))
		for index := range parts {
			parts[index] = u.report(t, g.run())
		}
		for _, whole := range []Report{mergedReport(t, parts...), mustRead(t, string(streamedMerge(t, parts...)))} {
			recorded := recordedHits(whole)
			for _, part := range parts {
				for path := range part.Files() {
					if _, found := whole.File(path); !found {
						t.Errorf(errLostFile, path)
					}
				}
				for hit := range recordedHits(part) {
					if !recorded[hit] {
						t.Errorf(errDropped, hit.site, hit.path, hit.subject)
					}
				}
			}
		}
	})
}
