'use client';

/**
 * @tier 3 · agents/[slug]-scoped. One question of the Grader editor: its type, its answers and
 * which of them pass.
 */

import {
  Button,
  Checkbox,
  FormField,
  Icon,
  Input,
  ModalColumns,
  SegmentedControl,
  Stack,
  Text,
  Textarea,
} from '@keelgate/hades';
import type { GraderProblem, GraderQuestionType } from '@keelgate/shared/api';
import {
  DEFAULT_BAND,
  newAnswer,
  NONE_OPTION,
  passSentence,
  withType,
  type AnswerDraft,
  type BandDraft,
  type QuestionDraft,
} from '../_lib/grader-form';

const TYPES = [
  { value: 'boolean', label: 'Yes or no' },
  { value: 'choice', label: 'Choice' },
  { value: 'scale', label: 'Scale' },
];

/** The two numbers of a pass and fail band. */
export function BandFields({
  value,
  onChange,
  error,
}: {
  value: BandDraft;
  onChange: (next: BandDraft) => void;
  error?: string;
}) {
  return (
    <Stack direction="horizontal" gap="cozy" wrap>
      <FormField label="Passes from" {...(error && { error })}>
        <Input
          inputMode="decimal"
          value={value.pass}
          onChange={(e) => onChange({ ...value, pass: e.target.value })}
        />
      </FormField>
      <FormField label="Fails up to">
        <Input
          inputMode="decimal"
          value={value.fail}
          onChange={(e) => onChange({ ...value, fail: e.target.value })}
        />
      </FormField>
    </Stack>
  );
}

function Mark({
  label,
  checked,
  onChange,
}: {
  label: string;
  checked: boolean;
  onChange: (next: boolean) => void;
}) {
  return (
    <Checkbox checked={checked} onChange={(next) => onChange(next)}>
      <Text as="span" size="supporting">
        {label}
      </Text>
    </Checkbox>
  );
}

/** One answer passes, is left out, or neither. */
const marked = (mark: 'passes' | 'skips', on: boolean) => ({
  [mark]: on,
  ...(on && { [mark === 'passes' ? 'skips' : 'passes']: false }),
});

export function GraderQuestionFields({
  question: q,
  number,
  problems,
  onChange,
  onRemove,
}: {
  question: QuestionDraft;
  number: number;
  /** The problems of this question. */
  problems: GraderProblem[];
  onChange: (next: QuestionDraft) => void;
  /** Absent for the only question. */
  onRemove?: () => void;
}) {
  const noun = q.type === 'scale' ? 'level' : 'option';
  const answersField = q.type === 'scale' ? 'levels' : 'options';
  const answerError = (index: number) =>
    problems.find((p) => p.field.startsWith(`${answersField}[${index}]`))?.message;
  const textError = problems.find((p) => p.field === 'question')?.message;
  const bandError = problems.find((p) => p.field === 'threshold')?.message;
  // What no field of the block shows is listed under it.
  const rest = problems.filter(
    (p) =>
      p.field !== 'question' &&
      !(p.field === 'threshold' && q.band) &&
      !(q.type !== 'boolean' && p.field.startsWith(`${answersField}[`)),
  );
  const patch = (key: string, next: Partial<AnswerDraft>) =>
    onChange({ ...q, answers: q.answers.map((a) => (a.key === key ? { ...a, ...next } : a)) });

  return (
    <Stack gap="cozy" role="group" aria-label={`Question ${number}`}>
      <Stack direction="horizontal" align="center" justify="between" gap="snug">
        <Text size="supporting" weight="emphasis">
          Question {number}
        </Text>
        {onRemove && (
          <Button
            variant="ghost"
            size="icon-sm"
            aria-label={`Remove question ${number}`}
            onClick={onRemove}
          >
            <Icon name="close" size="2xs" label="" />
          </Button>
        )}
      </Stack>
      <FormField label="What to ask about a run" {...(textError && { error: textError })}>
        <Textarea
          autoResize
          rows={2}
          value={q.question}
          placeholder="Did the agent run the tests before it finished?"
          onChange={(e) => onChange({ ...q, question: e.target.value })}
        />
      </FormField>
      <Stack direction="horizontal">
        <SegmentedControl
          aria-label={`Type of question ${number}`}
          value={q.type}
          onChange={(type) => onChange(withType(q, type as GraderQuestionType))}
          options={TYPES}
        />
      </Stack>

      {q.type === 'boolean' ? (
        <Stack direction="horizontal" align="center" gap="snug" wrap>
          <Text size="supporting">Passes on</Text>
          <SegmentedControl
            aria-label={`Passing answer of question ${number}`}
            value={q.expect ? 'yes' : 'no'}
            onChange={(v) => onChange({ ...q, expect: v === 'yes' })}
            options={[
              { value: 'yes', label: 'Yes' },
              { value: 'no', label: 'No' },
            ]}
          />
        </Stack>
      ) : (
        <Stack gap="cozy">
          {q.type === 'scale' && (
            <Text size="caption" color="muted">
              Levels go from lowest to highest. At least one level is for runs where the question
              does not apply, and leaves the question out.
            </Text>
          )}
          <ModalColumns>
            {q.answers.map((answer, index) => {
              const title = `${noun === 'level' ? 'Level' : 'Option'} ${index + 1}`;
              const error = answerError(index);
              return (
                <Stack key={answer.key} gap="tight">
                  <Stack direction="horizontal" align="center" gap="tight">
                    <Stack grow minWidth="none">
                      <Input
                        aria-label={`${title} of question ${number}`}
                        placeholder={title}
                        value={answer.description}
                        hasError={error !== undefined}
                        onChange={(e) => patch(answer.key, { description: e.target.value })}
                      />
                    </Stack>
                    <Button
                      variant="ghost"
                      size="icon-sm"
                      aria-label={`Remove ${title.toLowerCase()} of question ${number}`}
                      onClick={() =>
                        onChange({ ...q, answers: q.answers.filter((a) => a.key !== answer.key) })
                      }
                    >
                      <Icon name="close" size="2xs" label="" />
                    </Button>
                  </Stack>
                  {error && (
                    <Text size="caption" color="status-error">
                      {error}
                    </Text>
                  )}
                  <Stack direction="horizontal" gap="comfortable" wrap>
                    <Mark
                      label="Passes"
                      checked={answer.passes}
                      onChange={(on) => patch(answer.key, marked('passes', on))}
                    />
                    <Mark
                      label="Leaves the question out"
                      checked={answer.skips}
                      onChange={(on) => patch(answer.key, marked('skips', on))}
                    />
                  </Stack>
                </Stack>
              );
            })}
          </ModalColumns>
          {q.type === 'choice' && (
            <Stack gap="tight">
              <Text size="supporting" color="muted">
                {NONE_OPTION.description} Added to every choice.
              </Text>
              <Stack direction="horizontal" gap="comfortable" wrap>
                <Mark
                  label="Passes"
                  checked={q.none.passes}
                  onChange={(on) =>
                    onChange({ ...q, none: { ...q.none, ...marked('passes', on) } })
                  }
                />
                <Mark
                  label="Leaves the question out"
                  checked={q.none.skips}
                  onChange={(on) => onChange({ ...q, none: { ...q.none, ...marked('skips', on) } })}
                />
              </Stack>
            </Stack>
          )}
          {(q.type === 'choice' || q.answers.length < 10) && (
            <Stack direction="horizontal">
              <Button
                variant="ghost"
                size="sm"
                onClick={() => onChange({ ...q, answers: [...q.answers, newAnswer()] })}
              >
                <Icon name="plus" size="xs" />
                Add {noun}
              </Button>
            </Stack>
          )}
        </Stack>
      )}

      <Text size="caption" color="muted">
        {passSentence(q)}
      </Text>
      {q.band ? (
        <Stack gap="tight">
          <BandFields
            value={q.band}
            onChange={(band) => onChange({ ...q, band })}
            {...(bandError && { error: bandError })}
          />
          <Stack direction="horizontal">
            <Button variant="ghost" size="sm" onClick={() => onChange({ ...q, band: null })}>
              Use the Grader&apos;s thresholds
            </Button>
          </Stack>
        </Stack>
      ) : (
        <Stack direction="horizontal">
          <Button
            variant="ghost"
            size="sm"
            onClick={() =>
              onChange({
                ...q,
                band: { pass: String(DEFAULT_BAND.pass), fail: String(DEFAULT_BAND.fail) },
              })
            }
          >
            Own thresholds
          </Button>
        </Stack>
      )}
      {rest.map((p) => (
        <Text key={`${p.field}-${p.message}`} size="caption" color="status-error" role="alert">
          {p.message}
        </Text>
      ))}
    </Stack>
  );
}
