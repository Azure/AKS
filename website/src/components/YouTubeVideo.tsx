import React, { useEffect, useId, useRef, useState } from 'react';
import styles from './YouTubeVideo.module.css';

type Props = {
  videoId: string;
  title: string;
};

export default function YouTubeVideo({ videoId, title }: Props) {
  const [loaded, setLoaded] = useState(false);
  const noticeId = useId();
  const playerRef = useRef<HTMLIFrameElement>(null);

  useEffect(() => {
    if (loaded) {
      playerRef.current?.focus();
    }
  }, [loaded]);

  return (
    <div className={styles.video}>
      {loaded ? (
        <iframe
          ref={playerRef}
          className={styles.player}
          src={`https://www.youtube-nocookie.com/embed/${encodeURIComponent(videoId)}`}
          title={title}
          referrerPolicy="strict-origin-when-cross-origin"
          allow="encrypted-media; picture-in-picture; fullscreen"
          allowFullScreen
          tabIndex={0}
        />
      ) : (
        <div className={styles.placeholder}>
          <p>{title}</p>
          <p id={noticeId}>
            Loading this video connects to YouTube, which can collect data about
            your visit. No video or thumbnail is loaded until you choose to load it.
          </p>
          <button
            type="button"
            className="button button--primary"
            aria-describedby={noticeId}
            onClick={() => setLoaded(true)}
          >
            Load video from YouTube
          </button>
        </div>
      )}
    </div>
  );
}
