import {
  Activity, ArrowRight, BarChart3, Bot, BrainCircuit, Circle, CircleCheck, ClipboardCheck, ExternalLink, Eye, FileText, Flag,
  Flame, FlaskConical, Gauge, GitBranch, GitFork, History, Inbox, Layers, LayoutDashboard, LayoutGrid, List, Menu, Power,
  RadioTower, Search, Server, Shield, Target, TriangleAlert, X, Zap, type LucideIcon,
} from "lucide-react";

const ICONS: Record<string, LucideIcon> = {
  dashboard: LayoutDashboard,
  gauge: Gauge,
  target: Target,
  inbox: Inbox,
  alert: TriangleAlert,
  eye: Eye,
  flag: Flag,
  check: CircleCheck,
  flask: FlaskConical,
  layers: Layers,
  activity: Activity,
  flame: Flame,
  doc: FileText,
  github: GitFork,
  menu: Menu,
  close: X,
  shield: Shield,
  server: Server,
  search: Search,
  branch: GitBranch,
  bolt: Zap,
  brain: BrainCircuit,
  ext: ExternalLink,
  chart: BarChart3,
  list: List,
  grid: LayoutGrid,
  history: History,
  plans: ClipboardCheck,
  bot: Bot,
  power: Power,
  ring: Circle,
  tower: RadioTower,
};

export type IconName = keyof typeof ICONS;

/** Lucide stroke icon; decorative (aria-hidden) so labels come from adjacent text. Unknown names fall back to a circle. */
export function Icon({ name, className = "h-4 w-4" }: { name: IconName; className?: string }) {
  const Cmp = ICONS[name] ?? Circle;
  return <Cmp strokeWidth={1.8} aria-hidden="true" className={`shrink-0 ${className}`} />;
}

/** Small inline arrow replacing text arrows; inherits surrounding color. */
export function Arrow({ className = "" }: { className?: string }) {
  return <ArrowRight size={14} aria-hidden="true" className={`inline-block shrink-0 align-[-2px] ${className}`} />;
}
