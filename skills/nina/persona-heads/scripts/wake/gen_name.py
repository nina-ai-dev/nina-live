"""gen_name.py: a stand-in's wake-word clips from Paradee's voices (fsttm-live scripts/wakeword/gen_clips.py,
generalised to any name). Same voices, speeds, pitch, trimming and levels as Nina's.

  python gen_name.py NAME OUT_DIR [N_TRAIN 8000] [N_TEST 1000]
"""
import os, sys
import numpy as np
sys.path.insert(0, os.path.expanduser(os.environ.get("WAKEWORD_DIR", "~/repo/nina-ai-dev/fsttm-live/scripts/wakeword")))  # fsttm-live scripts/wakeword
import gen_clips as g

NAMES = ["Nina", "Solenne", "Juliette", "Teodor", "Silas", "Elio", "Starla"]
SPOKEN = {"Solenne": ["Solenne", "Soh-lenn"], "Teodor": ["Teodor", "Theodor"]}  # how the TTS says it best
NEAR = {
    "Solenne": ["Selene", "Solomon", "sullen", "solemn", "Solange", "Celine", "Colleen", "salon", "Sylvan",
                "so then", "Sorrento", "so long", "Siobhan", "Sharon", "Suzanne", "Lenny", "Selena", "so when"],
    "Juliette": ["Julie", "Julian", "jewelry", "Joliet", "Julio", "Colette", "Georgette", "Jillian",
                 "you'll get", "Annette", "Juliana", "Jolene", "Jules", "duet", "roulette", "Paulette"],
    "Teodor": ["Tudor", "Teddy", "Theo", "Todd", "tutor", "Thor", "Isador", "Tedder", "tenor", "Trevor",
               "to the door", "tea or", "Feodor", "Theodora", "Tyler", "today or", "Ted"],
    "Silas": ["silence", "sinus", "Sylvia", "Cilla", "Selma", "see less", "Cyrus", "Atlas", "Dallas",
              "silent", "Silo", "Sheila", "Silas Marner", "sly", "psyless", "Stylus", "Lucas", "Thomas"],
    "Elio": ["hello", "Hello?", "Ellie", "Eli", "Leo", "Elliot", "Helio", "yellow", "Emilio", "Julio",
             "Elijah", "a video", "Oreo", "Leila", "Ello", "Hey Leo", "radio", "rodeo", "Cleo", "Elmo"],
    "Starla": ["Stella", "Darla", "Carla", "starlight", "star", "Marla", "start a", "stellar", "Sara",
               "Starbucks", "star law", "Starling", "Scarlett", "Stanley", "Sparkle", "Stalin", "Karla"],
}

def positives(name):
    out = []
    for s in SPOKEN.get(name, [name]):
        out += [(6, s + "."), (4, s + "!"), (4, s + "?"), (2, s + ","), (1, s + "..."), (2, "Hey " + s + "."),
                (1, "Hey, " + s + "!"), (1, "Okay " + s + "."), (1, "Hi " + s + "."), (1, "Ah, " + s + "."),
                (1, s + ", " + s + "."), (1, s + ", please.")]
    return out

if __name__ == "__main__":
    name, out = sys.argv[1], sys.argv[2]
    n_train = int(sys.argv[3]) if len(sys.argv) > 3 else 8000
    n_test = int(sys.argv[4]) if len(sys.argv) > 4 else 1000
    rng = np.random.default_rng(1205)
    from openwakeword.data import generate_adversarial_texts
    try:  # needs the name in CMUdict; otherwise openWakeWord would download a phonemizer: the curated list alone then
        adv = generate_adversarial_texts(input_text=name.lower(), N=1500, include_partial_phrase=1.0, include_input_words=0.0)
        adv = [a for a in adv if name.lower() not in a.lower()]
    except Exception as e:
        print("no adversarial texts for", name, "(", e, "): the curated near words only", flush=True)
        adv = []
    others = [n for n in NAMES if n != name]
    negative = ([(3, w) for w in NEAR[name]] + [(3, o + ".") for o in others] + [(2, "Hey " + o + ".") for o in others]
                + [(1, a) for a in sorted(set(adv))])
    pos = positives(name)
    g.fill(os.path.join(out, "positive_train"), pos, n_train, rng)
    g.fill(os.path.join(out, "positive_test"), pos, n_test, rng)
    g.fill(os.path.join(out, "negative_train"), negative, n_train, rng)
    g.fill(os.path.join(out, "negative_test"), negative, n_test, rng)
