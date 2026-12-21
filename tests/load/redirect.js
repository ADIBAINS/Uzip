import http from "k6/http";
import { check } from "k6";
import { Rate } from "k6/metrics";

const throttle = __ENV.MODE === "throttle";
const throttled = new Rate("throttled");
const expected = throttle ? http.expectedStatuses(301, 302, 429) : http.expectedStatuses(301, 302);
export const options = {
  scenarios: {
    redirects: {
      executor: "constant-arrival-rate", rate: throttle ? 25 : 3,
      timeUnit: "1s", duration: throttle ? "30s" : "2m", preAllocatedVUs: 8, maxVUs: 35,
    },
  },
  thresholds: {
    http_req_failed: ["rate<0.01"], checks: ["rate>0.99"], dropped_iterations: ["count==0"],
    ...(throttle ? { throttled: ["rate>0.05"] } : { http_req_duration: ["p(95)<500"] }),
  },
};

export default function () {
  const response = http.get(`${__ENV.BASE_URL || "http://localhost:8081"}/${__ENV.ALIAS || "kube-workshop"}`, {
    redirects: 0, responseCallback: expected, headers: { "User-Agent": "UzipLoadBot/1" },
  });
  throttled.add(response.status === 429);
  check(response, {
    "redirect location or retry delay": r => r.status === 429 ? throttle && Number(r.headers["Retry-After"]) > 0
      : [301, 302].includes(r.status) && !!r.headers.Location,
  });
}
