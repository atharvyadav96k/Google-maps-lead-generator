FROM golang:1.27.5-trixie AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -o /out/scraper . \
 && CGO_ENABLED=0 go build -o /out/playwright github.com/mxschmitt/playwright-go/cmd/playwright

FROM debian:trixie-slim
ENV PLAYWRIGHT_BROWSERS_PATH=/opt/browsers PLAYWRIGHT_DRIVER_PATH=/opt/playwright-driver
COPY --from=build /out/playwright /usr/local/bin/playwright
RUN apt-get update \
 && apt-get install -y --no-install-recommends ca-certificates \
 && playwright install --with-deps chromium \
 && chmod -R a+rX /opt/browsers /opt/playwright-driver \
 && rm -rf /var/lib/apt/lists/* \
 && useradd --create-home app
COPY --from=build /out/scraper /usr/local/bin/scraper
# The browser is already installed above; do not download it at every start.
ENV SCRAPEMATE_SKIP_PLAYWRIGHT_BROWSER_INSTALL=1
USER app
CMD ["scraper"]
