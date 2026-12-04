IMAGE_NAME := blockchain-insight

# Build the API image (the Dockerfile also contains a separate migration target).
docker-build:
	docker build -f dockerfile --target runtime -t $(IMAGE_NAME):latest .

# Start the complete local stack; Compose applies migrations before starting the API.
docker-run:
	docker compose up --build

docker-stop:
	docker compose down

docker-logs:
	docker compose logs -f blockchain
