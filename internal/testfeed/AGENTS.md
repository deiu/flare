# internal/testfeed: the test feed

Builds the signed test feed from `testdata/golden/feed`, for engine tests (`Build`) and for programs (`BuildFeed`). Its key, `testdata/golden/feed/test.key`, must never sign a real feed.
