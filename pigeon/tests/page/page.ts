/**
 * One end of a call, for the tests alone: it takes the media of each connected call by itself and
 * shows both pictures. The part after # is the address of its WebSocket. With `contact` in its
 * address it is the contact's end, and with `bare` it has no sound and no picture of its own.
 */

interface Said {
  type: string;
  ok?: boolean;
  error?: { code: string };
  call?: { id: string; kind: string; state: string } | null;
  round?: number;
  offer?: boolean;
  signal?: { description?: RTCSessionDescriptionInit; candidate?: RTCIceCandidateInit };
}

/** What the tests read. */
interface Shown {
  state: string;
  peer: RTCPeerConnection | null;
}

const shown: Shown = { state: "waiting", peer: null };
Object.assign(globalThis, { shown });

const asks = new URLSearchParams(location.search);
const isContact = asks.has("contact");
const socket = new WebSocket(location.hash.slice(1));
const own = document.querySelector<HTMLVideoElement>("#own");
const other = document.querySelector<HTMLVideoElement>("#other");
let video = false;
let asked = 0;
let given: Promise<MediaStreamTrack[]> | null = null;

function ask(name: string, fields: object): void {
  asked += 1;
  socket.send(JSON.stringify({ id: asked, do: name, ...fields }));
}

function show(state: string): void {
  shown.state = state;
  const line = document.querySelector("#state");
  if (line) {
    line.textContent = state;
  }
}

/** What this end gives: a tone of its own as the sound, and the browser's false camera. */
async function tracks(): Promise<MediaStreamTrack[]> {
  if (asks.has("bare")) {
    return [];
  }
  const sound = new AudioContext();
  const tone = sound.createOscillator();
  const out = sound.createMediaStreamDestination();
  tone.connect(out);
  tone.start();
  const camera = video ? await navigator.mediaDevices.getUserMedia({ video: true }) : null;
  return [...out.stream.getTracks(), ...(camera?.getTracks() ?? [])];
}

function join({ call }: Said): void {
  if (call?.state === "connected") {
    video = call.kind === "video";
    ask("take_media", isContact ? {} : { call_id: call.id });
  }
}

function leave(state: string): void {
  shown.peer?.close();
  shown.peer = null;
  show(state);
}

async function begin(round: number, offers: boolean): Promise<void> {
  leave("joining");
  given ??= tracks();
  const mine = await given;
  const peer = new RTCPeerConnection();
  shown.peer = peer;
  const stream = new MediaStream(mine);
  if (own) {
    own.srcObject = stream;
  }
  peer.ontrack = () => {
    if (other) {
      other.srcObject = new MediaStream(peer.getReceivers().map((one) => one.track));
    }
  };
  peer.onicecandidate = ({ candidate }) => {
    if (candidate) {
      ask("signal", { round, signal: { candidate: candidate.toJSON() } });
    }
  };
  peer.onconnectionstatechange = () => {
    show(peer.connectionState);
  };
  for (const track of mine) {
    peer.addTrack(track, stream);
  }
  if (offers) {
    for (const kind of video ? ["audio", "video"] : ["audio"]) {
      if (!mine.some((track) => track.kind === kind)) {
        peer.addTransceiver(kind, { direction: "recvonly" });
      }
    }
    await peer.setLocalDescription();
    ask("signal", { round, signal: { description: peer.localDescription } });
  }
}

async function take(round: number, { description, candidate }: NonNullable<Said["signal"]>) {
  const { peer } = shown;
  if (peer && description) {
    await peer.setRemoteDescription(description);
    if (description.type === "offer") {
      await peer.setLocalDescription();
      ask("signal", { round, signal: { description: peer.localDescription } });
    }
  } else if (candidate) {
    await peer?.addIceCandidate(candidate);
  }
}

async function hear(said: Said): Promise<void> {
  switch (said.type) {
    case "hello":
    case "call_answered":
      join(said);
      break;
    case "media_ready":
      await begin(said.round ?? 0, said.offer ?? false);
      break;
    case "signal":
      await take(said.round ?? 0, said.signal ?? {});
      break;
    case "media_gone":
      leave("alone");
      break;
    case "call_ended":
      leave("ended");
      break;
    case "reply":
      if (said.error?.code === "media_taken") {
        show("taken");
      }
  }
}

/** Each message waits until the one before it is dealt with. */
let before = Promise.resolve();
socket.addEventListener("message", ({ data }) => {
  before = before
    .then(() => hear(JSON.parse(String(data)) as Said))
    .catch((error: unknown) => {
      show(`failed: ${String(error)}`);
    });
});
