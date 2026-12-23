package capture

import (
	"bytes"
	"encoding/json"
	"fmt"
	"time"

	"github.com/parquet-go/parquet-go"
)

const (
	lerobotChunkSize     = 1000
	lerobotFileBytes     = 64 << 20
	lerobotRowGroupBytes = 8 << 20
)

type lerobotFrame struct {
	EpisodeIndex     int64   `parquet:"episode_index"`
	FrameIndex       int64   `parquet:"frame_index"`
	Index            int64   `parquet:"index"`
	Timestamp        float32 `parquet:"timestamp"`
	TaskIndex        int64   `parquet:"task_index"`
	ExecutionID      string  `parquet:"execution_id"`
	Model            string  `parquet:"model"`
	Messages         string  `parquet:"messages"`
	Response         string  `parquet:"response"`
	PromptTokens     int64   `parquet:"prompt_tokens"`
	CompletionTokens int64   `parquet:"completion_tokens"`
	NextSuccess      *bool   `parquet:"next.success,optional"`
	NextDone         bool    `parquet:"next.done"`
}

type lerobotEpisode struct {
	EpisodeIndex int64    `parquet:"episode_index"`
	Tasks        []string `parquet:"tasks,list"`
	Length       int64    `parquet:"length"`
	DataChunk    int64    `parquet:"data/chunk_index"`
	DataFile     int64    `parquet:"data/file_index"`
	FromIndex    int64    `parquet:"dataset_from_index"`
	ToIndex      int64    `parquet:"dataset_to_index"`
	SessionKey   string   `parquet:"session_key"`
	Client       string   `parquet:"client"`
	Tags         []string `parquet:"tags,list"`
	Labels       []string `parquet:"labels,list"`
	Resolved     *bool    `parquet:"resolved,optional"`
	Reward       *float64 `parquet:"reward,optional"`
	OutcomeSrc   string   `parquet:"outcome_source"`
}

type lerobotTask struct {
	TaskIndex int64  `parquet:"task_index"`
	Task      string `parquet:"task"`
}

type lerobotPut func(name string, body []byte, contentType string) error

const parquetContentType = "application/vnd.apache.parquet"

type lerobotWriter struct {
	put                                 lerobotPut
	fileBytes, rowGroupBytes, chunkSize int

	dataBuf   bytes.Buffer
	data      *parquet.GenericWriter[lerobotFrame]
	fileIndex int
	fileRows  int64
	pending   int

	epBuf    bytes.Buffer
	eps      *parquet.GenericWriter[lerobotEpisode]
	episodes int

	tasks    map[string]int64
	taskList []lerobotTask
	index    int64
}

func newLeRobotWriter(put lerobotPut) *lerobotWriter {
	w := &lerobotWriter{put: put, fileBytes: lerobotFileBytes, rowGroupBytes: lerobotRowGroupBytes,
		chunkSize: lerobotChunkSize, tasks: map[string]int64{}}
	w.data = parquet.NewGenericWriter[lerobotFrame](&w.dataBuf, parquet.WriteBufferSize(0))
	w.eps = parquet.NewGenericWriter[lerobotEpisode](&w.epBuf, parquet.WriteBufferSize(0))
	return w
}

func (w *lerobotWriter) taskIndex(task string) int64 {
	if i, ok := w.tasks[task]; ok {
		return i
	}
	i := int64(len(w.taskList))
	w.tasks[task] = i
	w.taskList = append(w.taskList, lerobotTask{TaskIndex: i, Task: task})
	return i
}

func (w *lerobotWriter) dataName(fileIndex int) string {
	return fmt.Sprintf("data/chunk-%03d/file-%03d.parquet", fileIndex/w.chunkSize, fileIndex%w.chunkSize)
}

func (w *lerobotWriter) add(episode int, tr Trajectory, stripSystem bool) error {
	task := taskOf(tr.Session)
	if task == "" {
		task = tr.Session.Title
	}
	if task == "" {
		task = "untitled"
	}
	ti := w.taskIndex(task)
	start := tr.Session.FirstAt
	from := w.index
	for i, s := range tr.Steps {
		in := s.NewInput
		if i == 0 && s.System != "" && !stripSystem {
			in = append([]Message{{Role: "system", Content: s.System}}, in...)
		}
		msgs, _ := json.Marshal(in)
		resp, _ := json.Marshal(s.Response)
		ts := float32(0)
		if t, err := time.Parse(time.RFC3339Nano, s.Timestamp); err == nil && !start.IsZero() {
			ts = float32(t.Sub(start).Seconds())
		}
		f := lerobotFrame{EpisodeIndex: int64(episode), FrameIndex: int64(i), Index: w.index, Timestamp: ts, TaskIndex: ti,
			ExecutionID: s.ExecutionID, Model: s.Model, Messages: string(msgs), Response: string(resp),
			PromptTokens: int64(s.PromptTokens), CompletionTokens: int64(s.CompletionTokens), NextDone: i == len(tr.Steps)-1}
		if f.NextDone {
			f.NextSuccess = tr.Session.Resolved
		}
		if _, err := w.data.Write([]lerobotFrame{f}); err != nil {
			return fmt.Errorf("lerobot data: %w", err)
		}
		w.index++
		w.fileRows++
		w.pending += len(msgs) + len(resp) + len(s.ExecutionID) + len(s.Model) + 64
		if w.pending >= w.rowGroupBytes {
			if err := w.data.Flush(); err != nil {
				return fmt.Errorf("lerobot data: %w", err)
			}
			w.pending = 0
		}
	}
	src := ""
	if tr.Session.LabelSource != nil {
		src = *tr.Session.LabelSource
	}
	ep := lerobotEpisode{EpisodeIndex: int64(episode), Tasks: []string{task}, Length: int64(len(tr.Steps)),
		DataChunk: int64(w.fileIndex / w.chunkSize), DataFile: int64(w.fileIndex % w.chunkSize), FromIndex: from, ToIndex: w.index,
		SessionKey: tr.Session.SessionKey, Client: tr.Session.ClientName, Tags: nonNilTags(tr.Session.Tags),
		Labels: nonNilTags(tr.Session.Labels), Resolved: tr.Session.Resolved, Reward: tr.Session.Reward, OutcomeSrc: src}
	if _, err := w.eps.Write([]lerobotEpisode{ep}); err != nil {
		return fmt.Errorf("lerobot episodes: %w", err)
	}
	w.episodes++
	if w.dataBuf.Len()+w.pending >= w.fileBytes {
		return w.rollData()
	}
	return nil
}

func (w *lerobotWriter) rollData() error {
	if err := w.data.Close(); err != nil {
		return fmt.Errorf("lerobot data: %w", err)
	}
	if err := w.put(w.dataName(w.fileIndex), w.dataBuf.Bytes(), parquetContentType); err != nil {
		return err
	}
	w.fileIndex++
	w.fileRows, w.pending = 0, 0
	w.dataBuf.Reset()
	w.data.Reset(&w.dataBuf)
	return nil
}

func (w *lerobotWriter) finish(e *Export) error {
	if w.fileRows > 0 || w.fileIndex == 0 {
		if err := w.rollData(); err != nil {
			return err
		}
	}
	files := w.fileIndex
	if err := w.eps.Close(); err != nil {
		return fmt.Errorf("lerobot episodes: %w", err)
	}
	if err := w.put("meta/episodes/chunk-000/file-000.parquet", w.epBuf.Bytes(), parquetContentType); err != nil {
		return err
	}
	var tasks bytes.Buffer
	if err := parquet.Write(&tasks, w.taskList); err != nil {
		return fmt.Errorf("lerobot tasks: %w", err)
	}
	if err := w.put("meta/tasks.parquet", tasks.Bytes(), parquetContentType); err != nil {
		return err
	}
	info := map[string]any{
		"codebase_version": "v3.0", "robot_type": "tokevo-agent", "total_episodes": w.episodes,
		"total_frames": w.index, "total_tasks": len(w.taskList), "chunks_size": w.chunkSize,
		"total_chunks": (files + w.chunkSize - 1) / w.chunkSize, "data_files_size_in_mb": w.fileBytes >> 20, "fps": nil,
		"data_path": "data/chunk-{chunk_index:03d}/file-{file_index:03d}.parquet",
		"features": map[string]any{
			"episode_index": map[string]any{"dtype": "int64", "shape": []int{1}},
			"frame_index":   map[string]any{"dtype": "int64", "shape": []int{1}},
			"index":         map[string]any{"dtype": "int64", "shape": []int{1}},
			"timestamp":     map[string]any{"dtype": "float32", "shape": []int{1}},
			"task_index":    map[string]any{"dtype": "int64", "shape": []int{1}},
			"messages":      map[string]any{"dtype": "string", "shape": []int{1}, "info": "JSON: this step's new inputs (OpenAI chat messages)"},
			"response":      map[string]any{"dtype": "string", "shape": []int{1}, "info": "JSON: the assistant message"},
			"next.success":  map[string]any{"dtype": "bool", "shape": []int{1}},
			"next.done":     map[string]any{"dtype": "bool", "shape": []int{1}},
		},
		"tokevo": map[string]any{"export_id": e.ID, "envelope_version": EnvelopeVersion, "data_files": files},
	}
	infoJSON, _ := json.MarshalIndent(info, "", "  ")
	return w.put("meta/info.json", infoJSON, "application/json")
}
