<?php

namespace App\Data;

use App\Data\Casts\Upper;
use App\Data\Transformers\Shout;
use App\Models\User;
use Illuminate\Http\Request;
use Illuminate\Validation\Validator;
use Spatie\LaravelData\Attributes\Computed;
use Spatie\LaravelData\Attributes\WithCast;
use Spatie\LaravelData\Attributes\WithTransformer;
use Spatie\LaravelData\Data;

class UserData extends Data
{
    #[Computed]
    public string $initials;

    public function __construct(
        #[WithCast(Upper::class)]
        public string $name,
        #[WithTransformer(Shout::class)]
        public string $title,
        public ?AddressData $address = null,
    ) {
        $this->initials = substr($name, 0, 1);
    }

    public static function fromModel(User $user): self
    {
        return new self('model', 'user');
    }

    public static function fromRequest(Request $request): self
    {
        return new self('request', 'user');
    }

    public static function fromName(string $name, int $age = 0): self
    {
        return new self($name, 'user');
    }

    /**
     * @param list<User> $users
     * @return list<self>
     */
    public static function collectUsers(array $users): array
    {
        return [];
    }

    public static function prepareForPipeline(array $properties): array
    {
        return $properties;
    }

    public static function authorize(): bool
    {
        return true;
    }

    public static function rules(): array
    {
        return ['name' => ['required']];
    }

    public static function withValidator(Validator $validator): void
    {
    }

    public function with(): array
    {
        return ['initials' => $this->initials];
    }

    protected function includeProperties(): array
    {
        return [];
    }

    public static function allowedRequestIncludes(): ?array
    {
        return ['address'];
    }
}
