FROM node:20-alpine AS build_react_stage
RUN mkdir -p /home/react
WORKDIR /home/react

COPY client/package.json ./

RUN npm install
COPY client/ ./
ARG REACT_APP_BACKEND_URL
ENV REACT_APP_BACKEND_URL=${REACT_APP_BACKEND_URL}

RUN npm run build

FROM golang:1.25.2

WORKDIR /home/dhoon

# Install system dependencies
# Added 'curl' to the list
RUN apt-get update && apt-get install -y \
    python3 \
    ffmpeg \
    ca-certificates \
    curl \
    && apt-get clean \
    && rm -rf /var/lib/apt/lists/*

# Install yt-dlp nightly build
# This now downloads the nightly build directly instead of using pip
RUN curl -L https://github.com/yt-dlp/yt-dlp-nightly-builds/releases/latest/download/yt-dlp -o /usr/local/bin/yt-dlp && \
    chmod a+rx /usr/local/bin/yt-dlp

# Verify installations
RUN yt-dlp --version && ffmpeg -version

# Then copy Go dependencies (this layer can be cached if go.mod/go.sum don't change)
COPY server/go.mod server/go.sum ./
RUN go mod download

# Copy source code (this layer changes most often)
COPY server/ ./
ENV ENV=production

# Copy React build
RUN mkdir -p static
COPY --from=build_react_stage /home/react/build static

# Build the Go application
RUN go build -o dhoon

EXPOSE 5000

CMD ["/home/dhoon/dhoon","serve"]
