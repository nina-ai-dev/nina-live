package core

// QuestionOpen: a question of hers waits for the person's answer: a card of hers open (a held deed's confirm card, a
// which or a pick card) and not past its own lapse. Her voice keeps attending while one is (fsttm-live
// dialogue.Asking): the person's answer 30 s after her question is theirs to her, not an aside (nina-controller,
// 2026-12-19). No timer of its own: each card's Until is its kind's.
func (k *Core) QuestionOpen() bool {
	now := k.Cfg.Now()
	for _, v := range k.openViews() {
		if v.Until == 0 || now < v.Until {
			return true
		}
	}
	return false
}
