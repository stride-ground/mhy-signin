package pluginhost

import "time"

func testDeadline() time.Time { return time.Now().Add(time.Minute) }
