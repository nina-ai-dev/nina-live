package log

import "encoding/json"

// RememberFact saves the fact and makes it findable through recall in one transaction.
func (l *Log) RememberFact(at float64, fact string) error {
	data, err := json.Marshal(struct {
		Fact string `json:"fact"`
	}{fact})
	if err != nil {
		return err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	tx, err := l.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	ev := Event{Seq: l.last + 1, At: at, Stream: "memory", Kind: "fact", Data: data, V: 1}
	if err := insertEvent(tx, ev); err != nil {
		return err
	}
	if err := indexEpisode(tx, ev, "the person asked me to remember: "+fact); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	l.publish(ev)
	return nil
}

// ForgetFact removes all copies of an exact saved fact from recall and clears their events.
// Empty markers preserve event numbering, including if the last saved event was forgotten.
func (l *Log) ForgetFact(fact string) (bool, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	tx, err := l.db.Begin()
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	const saved = `stream = 'memory' AND kind = 'fact' AND trim(json_extract(data, '$.fact')) = ?`
	if _, err := tx.Exec(`DELETE FROM episodes WHERE kind = 'memory.fact' AND seq IN (SELECT seq FROM events WHERE `+saved+`)`, fact); err != nil {
		return false, err
	}
	changed, err := tx.Exec(`UPDATE events SET kind = 'forgotten', data = '{}' WHERE `+saved, fact)
	if err != nil {
		return false, err
	}
	count, err := changed.RowsAffected()
	if err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	return count > 0, nil
}
