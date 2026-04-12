FROM golang:1.26-alpine

WORKDIR /floqex/microservice

RUN go env -w GO111MODULE=on
RUN go env -w GOPROXY=https://goproxy.io,direct

COPY docker/entrypoint.sh /home/entrypoint.sh
RUN chmod +x /home/entrypoint.sh

RUN apk --no-cache add ffmpeg gcc g++

CMD ["sh", "-c", "/home/entrypoint.sh"]