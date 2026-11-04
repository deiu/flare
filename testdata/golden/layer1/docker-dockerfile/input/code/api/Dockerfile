FROM node:16-alpine AS build
RUN npm ci

FROM debian:buster
COPY --from=build /app /app
