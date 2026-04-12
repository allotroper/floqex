FROM node:lts-alpine

WORKDIR /floqex/frontend

ARG VITE_API_BASE=/api
ENV VITE_API_BASE=$VITE_API_BASE

COPY package.json package-lock.json ./
RUN npm ci

COPY . .
RUN npm run build

CMD ["sh", "-c", "cp -r /floqex/frontend/dist/. /output/"]
