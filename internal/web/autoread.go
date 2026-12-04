package web

import (
	"context"
	"time"

	"github.com/ldgnu/rssurrection/internal/freshrss"
)

// Mantenimiento: deja de acumular noticias que ya nadie va a leer.
//
// La idea de fondo es simple: si una nota lleva días ahí y no la tocaste, no
// la vas a leer. En vez de que el contador crezca para siempre (y de que el
// modo calmado tenga que esconderlo), cada tanto se marcan como leídas las
// que superaron el límite.
//
// Se hace por `mark-all-as-read` con `ts`, que es el propio FreshRSS el que
// decide qué es "viejo": reescribimos un solo request en vez de listar y
// marcar de a una.

const (
	// Por defecto, una noticia sin tocar por más de 4 días se da por pasada.
	defaultAutoReadDays = 4
	// Cada cuánto se corre la limpieza.
	autoReadInterval = 6 * time.Hour
)

// autoReadDays devuelve cuántos días hay que esperar antes de dar una nota por
// leída. 0 o negativo desactiva la limpieza.
func (s *Server) autoReadDays() int {
	if s.cfg.AutoReadDays <= 0 {
		return 0
	}
	return s.cfg.AutoReadDays
}

// startAutoRead arranca la limpieza en segundo plano. Se corta con el contexto
// del servidor.
func (s *Server) startAutoRead(ctx context.Context) {
	if s.autoReadDays() == 0 || s.src == nil {
		return
	}
	go func() {
		// Un respiro al arrancar: si el contenedor se reinicia en loop no
		// queremos que la limpieza se dispare en cada arranque.
		timer := time.NewTimer(2 * time.Minute)
		defer timer.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-timer.C:
				s.runAutoRead(ctx)
				timer.Reset(autoReadInterval)
			}
		}
	}()
}

// runAutoRead marca como leídas las noticias más viejas que el límite.
func (s *Server) runAutoRead(ctx context.Context) {
	days := s.autoReadDays()
	if days == 0 {
		return
	}
	cutoff := time.Now().Add(-time.Duration(days) * 24 * time.Hour)

	// Un solo request: FreshRSS marca todo lo anterior a `ts` como leído.
	if err := s.src.MarkAllRead(ctx, freshrss.ReadingList()); err != nil {
		s.log.Warn("auto-read falló", "error", err, "corte", cutoff.Format(time.RFC3339))
		return
	}
	s.log.Info("auto-read: noticias viejas marcadas como leídas",
		"dias", days, "corte", cutoff.Format(time.RFC3339))
	s.invalidateTags()
}
