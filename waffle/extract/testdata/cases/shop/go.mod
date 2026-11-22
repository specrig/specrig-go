module example.com/shop

go 1.27.0

require (
	github.com/rabbitmq/amqp091-go v0.0.0
	github.com/ribora/http v0.0.0
	github.com/ribora/waffle v0.0.0
	google.golang.org/grpc v0.0.0
)

replace (
	github.com/rabbitmq/amqp091-go => ./fake/amqp091
	github.com/ribora/http => ./fake/http
	github.com/ribora/waffle => ./fake/waffle
	google.golang.org/grpc => ./fake/grpc
)
