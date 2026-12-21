// Sample conversations for the Inbox screen until the module is connected (ROADMAP v1.6, docs/platform/inbox.md).
// Same story as the other sample screens: api 2.14.0 shipped at 13:58, checkout slowed from 14:02. Now is 14:46.

export type Channel = "widget" | "email" | "sentry" | "api";
export type Priority = "urgent" | "high" | "normal" | "low";
export type ConvStatus = "open" | "waiting" | "resolved";

/** Something the customer's session did in the five minutes before they wrote. `t` is seconds before the report. */
export type Moment = { t: number; kind: "page" | "click" | "error" | "request" | "rage"; label: string; bad?: boolean };

export type Message =
  | { kind: "customer"; at: string; text: string }
  | { kind: "member"; at: string; who: string; text: string }
  | { kind: "system"; at: string; text: string };

export type Conversation = {
  id: string;
  customer: { name: string; email: string; company?: string; plan: string; since: string; earlier: number };
  subject: string;
  channel: Channel;
  priority: Priority;
  status: ConvStatus;
  assignee?: string;
  team?: string;
  /** Minutes left to the reply target; negative is overdue. Absent once replied. */
  replyIn?: number;
  at: string;
  issue?: { id: string; title: string; events: number; people: number };
  incident?: { id: string; title: string };
  /** Other customers whose report links to the same issue. */
  sameIssue?: number;
  session?: { id: string; page: string; device: string; release: string; moments: Moment[] };
  failed?: { method: string; path: string; status: number; ms: number; trace: string }[];
  messages: Message[];
  label?: string;
};

const ISSUE = { id: "E-2041", title: "TypeError: Cannot read properties of undefined (reading 'total')", events: 1204, people: 318 };
const INCIDENT = { id: "142", title: "Checkout requests time out" };

const checkoutMoments = (rage: boolean): Moment[] => [
  { t: 290, kind: "page", label: "/cart" },
  { t: 240, kind: "click", label: "Proceed to checkout" },
  { t: 236, kind: "page", label: "/checkout" },
  { t: 180, kind: "request", label: "POST /api/quote 1.9 s", bad: true },
  { t: 120, kind: "click", label: "Place order" },
  { t: 118, kind: "request", label: "POST /api/checkout 504 after 30 s", bad: true },
  { t: 88, kind: "error", label: "TypeError reading 'total'", bad: true },
  ...(rage ? [{ t: 70, kind: "rage" as const, label: "6 clicks on Place order", bad: true }] : []),
  { t: 20, kind: "click", label: "Report a problem" },
];

export const conversations: Conversation[] = [
  {
    id: "c-1041",
    customer: { name: "Marta Kowalska", email: "marta@lumenstudio.pl", company: "Lumen Studio", plan: "Business", since: "Mar 2024", earlier: 3 },
    subject: "Can't place my order, button just spins",
    channel: "widget",
    priority: "urgent",
    status: "open",
    assignee: "Ana Novak",
    team: "Payments",
    replyIn: 6,
    at: "14:41",
    issue: ISSUE,
    incident: INCIDENT,
    sameIssue: 22,
    label: "checkout",
    session: { id: "s-8f21", page: "/checkout", device: "Chrome 131, macOS", release: "storefront 5.3.1", moments: checkoutMoments(true) },
    failed: [
      { method: "POST", path: "/api/checkout", status: 504, ms: 30000, trace: "e48940c2" },
      { method: "POST", path: "/api/quote", status: 200, ms: 1880, trace: "a1f0937d" },
    ],
    messages: [
      { kind: "customer", at: "14:41", text: "I've tried three times to place an order for the studio and the button just spins, then nothing. Card was not charged as far as I can see. We need these lamps by Friday." },
      { kind: "system", at: "14:41", text: "Linked to issue E-2041: her session hit this error 88 seconds before she wrote." },
      { kind: "system", at: "14:41", text: "Linked to incident 142, which affects /api/checkout." },
      { kind: "system", at: "14:41", text: "Assigned to Ana Novak by rule \"Checkout reports go to the on-call person in Payments\"." },
    ],
  },
  {
    id: "c-1040",
    customer: { name: "Jonas Weber", email: "j.weber@kesselhaus.de", company: "Kesselhaus GmbH", plan: "Team", since: "Aug 2025", earlier: 0 },
    subject: "Checkout error 504",
    channel: "email",
    priority: "high",
    status: "open",
    team: "Payments",
    replyIn: 18,
    at: "14:37",
    issue: ISSUE,
    incident: INCIDENT,
    sameIssue: 22,
    label: "checkout",
    session: { id: "s-77c0", page: "/checkout", device: "Firefox 133, Windows", release: "storefront 5.3.1", moments: checkoutMoments(false) },
    failed: [{ method: "POST", path: "/api/checkout", status: 504, ms: 30000, trace: "9c03e1aa" }],
    messages: [
      { kind: "customer", at: "14:37", text: "Hello, I get a 504 error when I try to pay. Is there a problem on your side? Regards, Jonas" },
      { kind: "system", at: "14:37", text: "Matched to customer by email; their last session hit issue E-2041. Linked." },
    ],
  },
  {
    id: "c-1039",
    customer: { name: "Priya Raman", email: "priya@orbitmail.io", plan: "Free", since: "Nov 2026", earlier: 1 },
    subject: "Order page broken on phone",
    channel: "sentry",
    priority: "high",
    status: "open",
    assignee: "Ana Novak",
    team: "Payments",
    replyIn: -4,
    at: "14:22",
    issue: ISSUE,
    incident: INCIDENT,
    sameIssue: 22,
    session: { id: "s-1d9e", page: "/checkout", device: "Safari 18, iOS", release: "storefront 5.3.1", moments: checkoutMoments(true) },
    failed: [{ method: "POST", path: "/api/checkout", status: 504, ms: 30000, trace: "71bb02fe" }],
    messages: [
      { kind: "customer", at: "14:22", text: "Sent from the feedback button: the order page doesn't work, I pressed pay several times." },
      { kind: "system", at: "14:22", text: "Arrived through the Sentry feedback widget with the session replay attached." },
    ],
  },
  {
    id: "c-1036",
    customer: { name: "Tomas Krejci", email: "tomas@krejci.cz", company: "Krejci Design", plan: "Business", since: "Jan 2023", earlier: 7 },
    subject: "Invoice for November shows the wrong VAT number",
    channel: "email",
    priority: "normal",
    status: "open",
    team: "Billing",
    replyIn: 142,
    at: "13:12",
    label: "billing",
    messages: [
      { kind: "customer", at: "13:12", text: "Hi, the November invoice has our old VAT number (CZ0123...). Could you reissue it with CZ8812...? Thanks." },
      { kind: "system", at: "13:12", text: "No product context: the report did not come from the app and the customer has no session today." },
    ],
  },
  {
    id: "c-1033",
    customer: { name: "Elena Rossi", email: "elena@casarossi.it", plan: "Team", since: "Jun 2025", earlier: 2 },
    subject: "Feature request: save a cart for later",
    channel: "widget",
    priority: "low",
    status: "waiting",
    assignee: "Petr Svoboda",
    team: "Product",
    at: "11:05",
    label: "feedback",
    messages: [
      { kind: "customer", at: "11:05", text: "It would be great to save a cart and come back to it next week, we order for several projects." },
      { kind: "member", at: "11:31", who: "Petr Svoboda", text: "Thanks Elena, noted. Would a shareable cart link work for your team, or do you need it tied to your account?" },
    ],
  },
  {
    id: "c-1029",
    customer: { name: "Daniel Okafor", email: "daniel@okafor.co.uk", plan: "Business", since: "Feb 2024", earlier: 4 },
    subject: "Password reset email never arrives",
    channel: "api",
    priority: "normal",
    status: "resolved",
    assignee: "Ana Novak",
    team: "Accounts",
    at: "Yesterday",
    messages: [
      { kind: "customer", at: "Dec 18", text: "Reset email doesn't arrive, checked spam." },
      { kind: "member", at: "Dec 18", who: "Ana Novak", text: "Found it: our mail provider had your address on a bounce list after a full mailbox in October. Removed, please try again." },
      { kind: "customer", at: "Dec 18", text: "Got it, thanks!" },
    ],
  },
];

export const replies = [
  { label: "We are on it", text: "Thanks for telling us. Checkout is slow for some customers since 14:02 and the team is fixing it now. Your card was not charged for failed attempts. I will write here as soon as it works again." },
  { label: "Fixed, try again", text: "It is fixed: orders go through again since 15:10. Sorry for the trouble, and thanks for the report, it helped us find it." },
  { label: "Ask for details", text: "Thanks! Could you tell me roughly when this happened and which page you were on? That lets me find your session." },
];
