import styles from "./App.module.css";

export const App = () => (
  <main class={styles.shell}>
    <section class={styles.card} aria-labelledby="nartctl-title">
      <p class={styles.eyebrow}>Personal sandbox orchestration</p>
      <h1 class={styles.title} id="nartctl-title">
        nartctl
      </h1>
      <p class={styles.description}>
        Phase 0 establishes the Controller, Host, Guest, domain, protocol, and release contracts.
      </p>
    </section>
  </main>
);
