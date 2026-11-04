module example.com/demo

go 1.22

require (
	example.com/fork v1.2.0
	example.com/local v1.0.0
	github.com/google/uuid v1.6.0
)

replace example.com/local => ../local

replace example.com/fork => example.com/forked v1.2.1
