package modelrouter

import (
	"bytes"
	"encoding/json"
)

const TierQuestionID = "tier"

const tierInstructions = "Which model tier is the cheapest one that would answer the `request` well? " +
	"The `request` may be a short follow-up; judge it in the context of the `earlier_requests` " +
	"from the same conversation."

const TaskQuestionID = "task"

const taskInstructions = "What kind of work does the `request` mainly ask for? Judge the work the user wants done, " +
	"not the subject they mention. The `request` may be a short follow-up; judge it in the context of the " +
	"`earlier_requests` from the same conversation."

const CorrectionQuestionID = "correction"

const correctionInstructions = "Is the `request` a complaint, correction or retry because an earlier answer in this " +
	"conversation (see `earlier_requests`) was wrong, incomplete or did not work?"

type SystemOneRequest struct {
	State     State                     `json:"state"`
	Model     string                    `json:"model"`
	Questions map[string]ChoiceQuestion `json:"questions"`
}

type ChoiceQuestion struct {
	Type         string          `json:"type"`
	Instructions string          `json:"instructions"`
	Criteria     OrderedCriteria `json:"criteria"`
}

type Criterion struct {
	Option      string
	Description string
}

type OrderedCriteria []Criterion

func (c OrderedCriteria) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, cr := range c {
		if i > 0 {
			b.WriteByte(',')
		}
		k, err := json.Marshal(cr.Option)
		if err != nil {
			return nil, err
		}
		v, err := json.Marshal(cr.Description)
		if err != nil {
			return nil, err
		}
		b.Write(k)
		b.WriteByte(':')
		b.Write(v)
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

func TierQuestion(tiers []Tier) ChoiceQuestion {
	criteria := make(OrderedCriteria, 0, len(tiers))
	for _, t := range tiers {
		criteria = append(criteria, Criterion{Option: t.Name, Description: t.Description})
	}
	return ChoiceQuestion{Type: "choice", Instructions: tierInstructions, Criteria: criteria}
}

func TaskQuestion(tasks []Task) ChoiceQuestion {
	criteria := make(OrderedCriteria, 0, len(tasks))
	for _, t := range tasks {
		criteria = append(criteria, Criterion{Option: t.Name, Description: t.Description})
	}
	return ChoiceQuestion{Type: "choice", Instructions: taskInstructions, Criteria: criteria}
}

func CorrectionQuestion() ChoiceQuestion {
	return ChoiceQuestion{Type: "noul", Instructions: correctionInstructions, Criteria: OrderedCriteria{
		{Option: "true", Description: "The user says the previous answer failed, was wrong, misunderstood them, or asks to redo it"},
		{Option: "false", Description: "The user continues, accepts, extends or asks something new"},
	}}
}

type SystemOneResponse struct {
	Model   string                  `json:"model"`
	Answers map[string]ChoiceAnswer `json:"answers"`
	Usage   struct {
		InputTokens  int `json:"input_tokens"`
		OutputTokens int `json:"output_tokens"`
	} `json:"usage"`
}

type ChoiceAnswer struct {
	Type          string             `json:"type"`
	Choice        string             `json:"choice"`
	Probabilities map[string]float64 `json:"probabilities"`
	Confidence    float64            `json:"confidence"`
	Noul          *float64           `json:"noul,omitempty"`
}
