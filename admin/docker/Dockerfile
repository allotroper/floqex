FROM node:lts-alpine AS build
WORKDIR /floqex/admin
COPY package.json package-lock.json ./
RUN npm ci
COPY . .
RUN npm run build

FROM nginx:alpine
COPY docker/nginx.conf /etc/nginx/conf.d/default.conf
COPY --from=build /floqex/admin/dist/ /usr/share/nginx/html/
EXPOSE 5174
