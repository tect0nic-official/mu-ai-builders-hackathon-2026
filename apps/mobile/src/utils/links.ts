import { GITHUB_REPO_URL, normalizeBaseUrl } from "./config";

export interface LinkItem {
  key: string;
  label: string;
  description: string;
  url: string;
}

export interface LinkGroup {
  title: string;
  links: LinkItem[];
}

export interface DerivedHosts {
  protocol: string;
  host: string;
  api: string;
}

/** Hosts come from the configured API base URL; ports follow the local observability stack. */
export function deriveHosts(baseUrl: string): DerivedHosts {
  const api = normalizeBaseUrl(baseUrl);
  const match = /^(https?):\/\/([^/]+)/i.exec(api);
  const protocol = match?.[1]?.toLowerCase() ?? "http";
  const authority = match?.[2] ?? "160.25.5.64:8080";
  const host = authority.replace(/:\d+$/, "");
  return { protocol, host, api };
}

function lokiExploreUrl(grafana: string): string {
  const left = {
    datasource: "loki",
    queries: [{ refId: "A", expr: '{service_name=~".+"}', editorMode: "code" }],
    range: { from: "now-1h", to: "now" }
  };
  return `${grafana}/explore?orgId=1&left=${encodeURIComponent(JSON.stringify(left))}`;
}

export function buildLinkGroups(baseUrl: string): LinkGroup[] {
  const { protocol, host, api } = deriveHosts(baseUrl);
  const grafana = `${protocol}://${host}:3000`;
  const prometheus = `${protocol}://${host}:9090`;

  return [
    {
      title: "Dashboards & traces",
      links: [
        { key: "grafana", label: "Grafana", description: "Dashboards and alerts", url: grafana },
        { key: "tempo", label: "Tempo", description: "TraceQL search", url: `${protocol}://${host}:3200` }
      ]
    },
    {
      title: "Logs",
      links: [
        {
          key: "loki",
          label: "Loki (Grafana Explore)",
          description: "Log streams via Grafana Explore",
          url: lokiExploreUrl(grafana)
        }
      ]
    },
    {
      title: "Metrics",
      links: [
        { key: "prometheus", label: "Prometheus", description: "Metrics explorer and targets", url: prometheus },
        { key: "api-1", label: "api-1 /metrics", description: "RED metrics for API instance 1", url: `${protocol}://${host}:8001/metrics` },
        { key: "api-2", label: "api-2 /metrics", description: "RED metrics for API instance 2", url: `${protocol}://${host}:8002/metrics` },
        { key: "worker", label: "worker /metrics", description: "Outbox worker metrics", url: `${protocol}://${host}:8003/metrics` }
      ]
    },
    {
      title: "Platform",
      links: [
        { key: "api", label: "API via nginx", description: "Configured API base URL", url: api },
        { key: "github", label: "GitHub repository", description: "Source, issues and CI", url: GITHUB_REPO_URL }
      ]
    }
  ];
}
