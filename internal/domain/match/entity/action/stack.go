package action

// IsBlockedIn consulta os movimentos anteriores na fila, em ordem de
// chegada. Uma imitação também espera e faz esperar, sem virar origem de
// deslocamento ou de cancelamento em cascata. Move.StackedOn conserva
// essa dependência física, que a projeção para um terceiro não expõe.
//
// A sessão e a prévia usam a mesma regra. Quando o anterior sai da fila
// real ou simulada, o próximo fica livre imediatamente.
func (a *Action) IsBlockedIn(pending []*Action) bool {
	if a.Move == nil {
		return false
	}
	for _, p := range pending {
		if p.GetID() == a.GetID() {
			break
		}
		if p.GetID() == a.Move.StackedOn || p.Move != nil && p.GetActorID() == a.GetActorID() {
			return true
		}
	}
	return false
}
