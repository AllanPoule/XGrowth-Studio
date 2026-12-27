package main

// Arrêt des CLI d'IA : une CLI lancée par le studio s'arrête avec tous les
// processus de son groupe, et l'arrêt du studio attend la fin des demandes qui
// en ont lancé une.
//
// Limite : un sous-processus qui se détache exprès (setsid) ou qui change
// seulement de groupe (setpgid) n'est pas arrêté. Il ne retient ni la demande ni
// l'arrêt du studio.

import (
	"context"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"sync"
	"syscall"
	"time"
)

// cliWaitDelay : attente de la sortie d'une CLI finie ou arrêtée, quand un
// sous-processus la garde ouverte. Plus court que requestStopWait.
const cliWaitDelay = 2 * time.Second

// runGroup lance cmd (créé par exec.CommandContext) dans son propre groupe de
// processus et arrête tout le groupe à la fin, quelle qu'elle soit. La session est
// neuve aussi : sans terminal, la CLI ne peut pas être suspendue par lui.
func runGroup(cmd *exec.Cmd) error {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.WaitDelay = cliWaitDelay
	cmd.Cancel = func() error {
		if errors.Is(cmd.Process.Signal(syscall.Signal(0)), os.ErrProcessDone) {
			return os.ErrProcessDone // numéro déjà rendu au système : voir killLeftovers
		}
		if err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL); err != nil {
			return cmd.Process.Kill()
		}
		return nil
	}
	err := cmd.Run()
	if cmd.Process != nil {
		killLeftovers(cmd.Process.Pid)
	}
	return err
}

// killLeftovers arrête ce qui reste du groupe d'une CLI finie. Le système ne
// redonne pas le numéro d'un groupe encore peuplé : si un processus le porte, le
// groupe était vide et ce processus n'est pas à nous.
func killLeftovers(pid int) {
	if errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) {
		_ = syscall.Kill(-pid, syscall.SIGKILL)
	}
}

// cliRequests compte les demandes HTTP qui ont lancé une CLI, jusqu'à la fin de
// leur traitement : une réponse payée est enregistrée avant la sortie. Les autres
// demandes, dont les envois vers X, ne sont ni comptées ni attendues.
type cliRequests struct {
	ctx context.Context // celui du serveur

	mu   sync.Mutex
	n    int
	idle chan struct{} // fermé quand n revient à 0 ; nil si personne n'attend
}

type cliRequestKey struct{}

// cliRequest est porté par le contexte d'une demande HTTP.
type cliRequest struct {
	all     *cliRequests
	started bool // protégé par all.mu
}

func (c *cliRequests) handler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := &cliRequest{all: c}
		defer q.end()
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), cliRequestKey{}, q)))
	})
}

// cliContext lie une CLI à l'arrêt du serveur, sans attendre que la coupure de la
// connexion annule la demande. Hors d'une demande HTTP, ctx est rendu tel quel.
func cliContext(ctx context.Context) (context.Context, context.CancelFunc) {
	q, _ := ctx.Value(cliRequestKey{}).(*cliRequest)
	if q == nil {
		return ctx, func() {}
	}
	ctx, cancel := context.WithCancel(ctx)
	if !q.begin() {
		cancel()
		return ctx, cancel
	}
	unlink := context.AfterFunc(q.all.ctx, cancel)
	return ctx, func() { unlink(); cancel() }
}

// begin compte la demande ; false si le serveur s'arrête : ne rien lancer.
func (q *cliRequest) begin() bool {
	q.all.mu.Lock()
	defer q.all.mu.Unlock()
	if q.all.ctx.Err() != nil {
		return false
	}
	if !q.started {
		q.started = true
		q.all.n++
	}
	return true
}

func (q *cliRequest) end() {
	q.all.mu.Lock()
	defer q.all.mu.Unlock()
	if !q.started {
		return
	}
	if q.all.n--; q.all.n == 0 && q.all.idle != nil {
		close(q.all.idle)
		q.all.idle = nil
	}
}

// wait attend la fin des demandes comptées, max au plus ; false si l'une d'elles
// tourne encore. Le contexte du serveur est déjà annulé : aucune ne s'ajoute.
func (c *cliRequests) wait(max time.Duration) bool {
	c.mu.Lock()
	if c.n == 0 {
		c.mu.Unlock()
		return true
	}
	if c.idle == nil {
		c.idle = make(chan struct{})
	}
	idle := c.idle
	c.mu.Unlock()
	select {
	case <-idle:
		return true
	case <-time.After(max):
		return false
	}
}
