const copyButton = document.querySelector(".command button");

if (copyButton) {
  copyButton.addEventListener("click", async () => {
    const command = copyButton.closest(".command")?.dataset.copy;
    if (!command) return;

    try {
      await navigator.clipboard.writeText(command);
      const label = copyButton.querySelector(".copy-label");
      if (label) label.textContent = "copied";
      window.setTimeout(() => {
        if (label) label.textContent = "copy";
      }, 1600);
    } catch {
      copyButton.setAttribute("aria-label", "Could not copy command");
    }
  });
}

const observer = new IntersectionObserver((entries) => {
  for (const entry of entries) {
    if (entry.isIntersecting) entry.target.classList.add("is-visible");
  }
}, { threshold: 0.12 });

for (const element of document.querySelectorAll(".feature-card, .modes-card, .signal-strip")) {
  observer.observe(element);
}
