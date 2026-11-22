// The container hands the outbox to whatever asks for a Publisher.
package wire

import (
	"github.com/ribora/waffle/tools/outbox"
	"github.com/ribora/waffle/tools/scribus"
)

var Publisher outbox.Publisher

var Handlers []scribus.Handler
