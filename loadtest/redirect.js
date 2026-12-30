import http from "k6/http";
import { check } from "k6";

const BASE = "http://host.docker.internal:4000";

export const options = {
  vus: 45,
  duration: "30s",
  thresholds: {
    http_req_duration: ["p(95)<100"],
    http_req_failed: ["rate<0.001"],
  },
};

export function setup() {
  const res = http.post(
    `${BASE}/links`,
    JSON.stringify({ url: "https://go.dev" }),
  );
  check(res, { created: (r) => r.status === 201 });
  return { code: res.json("short_code") };
}

export default function (data) {
  const res = http.get(`${BASE}/${data.code}`, { redirects: 0 });
  check(res, { "is 302": (r) => r.status === 302 });
}
