import { HttpResponse, http } from "msw";

export const handlers = [
  http.get("http://localhost/api/health", () =>
    HttpResponse.json({
      status: "ok",
      incarnationId: "99999999-9999-4999-8999-999999999999",
    }),
  ),
];
