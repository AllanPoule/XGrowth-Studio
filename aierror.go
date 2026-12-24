package main

// Erreurs montrées à l'utilisateur. Le message d'un fournisseur (IA ou X) peut
// contenir un secret, un chemin ou le texte d'un post : il ne sort jamais, ni à
// l'écran, ni dans la réponse de l'API, ni au journal. Il est remplacé par une
// phrase fixe ; la cause reste reconnaissable par errors.Is.

import (
	"context"
	"errors"
	"fmt"
	"regexp"
)

// ownError : message écrit par le studio, sans rien du fournisseur, à montrer
// tel quel.
type ownError struct{ error }

func (e ownError) Unwrap() error { return e.error }

type aiError struct{ cause error }

func (e aiError) Unwrap() error { return e.cause }

func (e aiError) Error() string {
	switch {
	case errors.Is(e.cause, errAIAnswered):
		return "L'IA a répondu, mais sa réponse est inutilisable (refus, réponse coupée ou illisible). Réessayez ; si cela se répète, changez de modèle dans Réglages."
	case errors.Is(e.cause, context.DeadlineExceeded):
		return "L'IA n'a pas répondu à temps. Réessayez dans quelques minutes."
	case errors.Is(e.cause, context.Canceled):
		return "La demande à l'IA a été interrompue. Relancez-la."
	default:
		return "L'appel à l'IA a échoué. Vérifiez la connexion et le quota de votre IA (Réglages, bouton « Tester »), puis réessayez."
	}
}

// safeAIError remplace l'erreur d'un appel IA par une phrase fixe.
func safeAIError(err error) error {
	var own ownError
	if err == nil || errors.As(err, &own) {
		return err
	}
	return aiError{err}
}

var xErrorCodeRe = regexp.MustCompile(`^[A-Za-z0-9_]{1,40}$`)

// agentxError : erreur rendue par agentx. Son message reste disponible pour le
// reste du studio ; seul le code est montré après une lecture.
type agentxError struct{ sub, message, code string }

func (e *agentxError) Error() string {
	return fmt.Sprintf("agentx %s : %s (%s)", e.sub, e.message, e.code)
}

// xReadError décrit l'échec d'une lecture sur X : une catégorie et au plus un
// code, jamais le corps de la réponse ni la sortie d'une commande.
func xReadError(err error) string {
	const advice = " : vérifiez la connexion du compte (Réglages, bouton « Vérifier »), puis réessayez"
	var own ownError
	var api *xapiHTTPError
	var ax *agentxError
	switch {
	case errors.As(err, &own):
		return own.Error()
	case errors.As(err, &api):
		return fmt.Sprintf("lecture sur X refusée (HTTP %d)%s", api.status, advice)
	case errors.As(err, &ax) && xErrorCodeRe.MatchString(ax.code):
		return fmt.Sprintf("lecture sur X impossible (%s)%s", ax.code, advice)
	case errors.Is(err, context.DeadlineExceeded):
		return "lecture sur X impossible (délai dépassé) : réessayez dans quelques minutes"
	default:
		return "lecture sur X impossible" + advice
	}
}
