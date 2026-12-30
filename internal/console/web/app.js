const fileInput = document.querySelector("#file-input");
const folderInput = document.querySelector("#folder-input");
const uploadStatus = document.querySelector("#upload-status");
const chatForm = document.querySelector("#chat-form");
const questionInput = document.querySelector("#question");
const conversation = document.querySelector("#conversation");
const activityList = document.querySelector("#activity-list");
const docCount = document.querySelector("#doc-count");

let indexedDocuments = 0;

async function uploadFiles(files) {
  if (!files.length) {
    console.log("No files selected");
    return;
  }
  uploadStatus.textContent = `Uploading ${files.length} file${files.length === 1 ? "" : "s"}…`;
  const form = new FormData();
  for (const file of files)
    form.append("files", file, file.webkitRelativePath || file.name);
  try {
    // Create HTTP request
    // https://code-with-amitk.github.io/Networking/OSI-Layers/Layer-7/HTTP/AdvDis_Features_Methods.html#methods
    const response = await fetch("/api/documents", {
      method: "POST",
      body: form,
    });
    console.log("response:", response);

    const payload = await response.json();
    const results = payload.results || [];
    const indexed = results.filter((item) => item.status === "indexed");
    const failed = results.filter((item) => item.status !== "indexed");
    indexedDocuments += indexed.length;
    docCount.textContent = String(indexedDocuments);
    if (failed.length) {
      uploadStatus.textContent = `${indexed.length} indexed, ${failed.length} failed: ${failed.map((item) => `${item.filename} — ${item.error}`).join("; ")}`;
    } else {
      uploadStatus.textContent = `${indexed.length} file${indexed.length === 1 ? "" : "s"} indexed successfully.`;
    }
    for (const item of indexed)
      addActivity(
        `Indexed ${item.filename}`,
        `${item.chunks} searchable chunks`,
      );
  } catch (error) {
    uploadStatus.textContent = `Upload failed: ${error.message}`;
  } finally {
    fileInput.value = "";
    folderInput.value = "";
  }
}

fileInput.addEventListener("change", () => uploadFiles([...fileInput.files]));
folderInput.addEventListener("change", () =>
  uploadFiles([...folderInput.files]),
);

// submit button will land here
chatForm.addEventListener("submit", async (event) => {
  // Prevent browser to reload/navigate the page.
  event.preventDefault();

  const query = questionInput.value.trim();
  if (!query) return;
  console.log("User's Query: " + query);

  // Create HTML div element
  /*
<div class="chat-turn user">
  <p>query</p>
</div>
*/
  addMessage("user", query);
  questionInput.value = "";

  /*
<div class="chat-turn assistant">
  <p>Searching your workspace…</p>
</div>
*/
  const answerNode = addMessage("assistant", "Searching your workspace…");
  const button = chatForm.querySelector("button");
  button.disabled = true;
  try {
    const response = await fetch("/api/chat", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ query }),
    });

    const payload = await response.json().catch(() => ({}));
    if (!response.ok)
      throw new Error(payload.error || `Request failed (${response.status})`);
    answerNode.replaceChildren();
    const text = document.createElement("p");
    text.textContent = payload.answer;
    answerNode.append(text);
    if (payload.citations?.length) {
      const citationBox = document.createElement("div");
      citationBox.className = "citations";
      const heading = document.createElement("strong");
      heading.textContent = "Sources";
      citationBox.append(heading);
      payload.citations.forEach((citation, index) => {
        const details = document.createElement("details");
        const summary = document.createElement("summary");
        summary.textContent = `[${index + 1}] ${citation.source_name}`;
        const excerpt = document.createElement("p");
        excerpt.textContent = citation.text;
        details.append(summary, excerpt);
        citationBox.append(details);
      });
      answerNode.append(citationBox);
    }
    const feedback = document.createElement("div");
    feedback.className = "feedback-actions";
    const feedbackLabel = document.createElement("span");
    feedbackLabel.textContent = "Was this helpful?";
    feedback.append(feedbackLabel);
    for (const [label, helpful] of [
      ["Yes", true],
      ["No", false],
    ]) {
      const feedbackButton = document.createElement("button");
      feedbackButton.type = "button";
      feedbackButton.textContent = label;
      feedbackButton.addEventListener(
        "click",
        async () => {
          feedbackButton.disabled = true;
          try {
            const response = await fetch("/api/feedback", {
              method: "POST",
              headers: { "Content-Type": "application/json" },
              body: JSON.stringify({ helpful }),
            });
            if (!response.ok)
              throw new Error(`Feedback failed (${response.status})`);
            feedbackLabel.textContent = "Thanks for your feedback";
            addActivity(
              "Submitted answer feedback",
              "Recorded in the local audit trail",
            );
          } catch {
            feedbackLabel.textContent = "Feedback could not be saved";
            feedbackButton.disabled = false;
          }
        },
        { once: true },
      );
      feedback.append(feedbackButton);
    }
    answerNode.append(feedback);
    addActivity(
      "Asked a workspace question",
      payload.no_evidence
        ? "No matching evidence found"
        : "Answer returned with citations",
    );
  } catch (error) {
    answerNode.classList.add("error");
    answerNode.textContent = error.message;
  } finally {
    button.disabled = false;
  }
});

/*
<div class="chat-turn user">
  <p>
    text
  </p>
</div>
*/
function addMessage(role, text) {
  const item = document.createElement("div");
  item.className = `chat-turn ${role}`;
  const paragraph = document.createElement("p");
  paragraph.textContent = text;
  item.append(paragraph);
  conversation.append(item);
  item.scrollIntoView({ block: "nearest", behavior: "smooth" });
  return item;
}

function addActivity(title, description) {
  const empty = activityList.querySelector(".empty-activity");
  if (empty) empty.remove();
  const item = document.createElement("div");
  item.className = "activity-item";
  const mark = document.createElement("span");
  mark.className = "activity-mark";
  mark.textContent = "✓";
  const label = document.createElement("span");
  const name = document.createElement("strong");
  name.textContent = title;
  const detail = document.createElement("small");
  detail.textContent = description;
  label.append(name, detail);
  item.append(mark, label);
  activityList.prepend(item);
}

document.querySelector("#clear-activity").addEventListener("click", () => {
  activityList.replaceChildren();
  const empty = document.createElement("div");
  empty.className = "empty-activity";
  empty.innerHTML =
    '<span aria-hidden="true">◷</span><p>Your workspace activity will appear here.</p>';
  activityList.append(empty);
});

async function loadSources() {
  const container = document.querySelector("#connectors");
  try {
    const response = await fetch("/api/sources");
    if (!response.ok) throw new Error("Could not load connectors");
    const result = await response.json();
    for (const source of result.sources) {
      if (source.id === "direct_upload") continue;
      const chip = document.createElement("span");
      chip.className = "connector-chip";
      chip.textContent = `${source.name} · OAuth not configured`;
      chip.title =
        "An administrator must configure the provider OAuth app before connection.";
      container.append(chip);
    }
  } catch {
    container.textContent = "Connector list is unavailable.";
  }
}
loadSources();
