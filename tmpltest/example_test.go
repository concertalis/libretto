package tmpltest_test

import (
	"github.com/concertalis/libretto"
	"github.com/concertalis/libretto/tmpltest"
)

// Run takes a testing.TB, so a test invokes it rather than an example body:
//
//	func TestViews(t *testing.T) {
//		tmpltest.Run(t, libretto.Config{
//			Workspace: libretto.Workspace{Dir: "."},
//			Entry:     "views",
//		})
//	}
//
// The @test syntax is provisional, but Run is the stable Go entry point: a
// future syntax still runs through this function.
func ExampleRun() {
	_ = tmpltest.Run
	_ = libretto.Config{}
}
