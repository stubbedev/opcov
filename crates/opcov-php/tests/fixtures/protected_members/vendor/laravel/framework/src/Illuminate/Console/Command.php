<?php

namespace Illuminate\Console;

use Illuminate\Contracts\Console\Isolatable;
use Symfony\Component\Console\Command\Command as SymfonyCommand;

class Command extends SymfonyCommand
{
    protected $signature;

    protected $name;

    protected $description = '';

    protected $help = '';

    protected $hidden = false;

    protected $isolated = false;

    protected $isolatedExitCode = self::SUCCESS;

    protected $aliases;

    public const SUCCESS = 0;

    public function __construct()
    {
        if (isset($this->signature)) {
            parent::__construct($this->signature);
        } else {
            parent::__construct($this->name);
        }

        if (! empty($this->description)) {
            $this->setDescription($this->description);
        }

        if (! empty($this->help)) {
            $this->setHelp($this->help);
        }

        $this->setHidden($this->isHidden());

        if (isset($this->aliases)) {
            $this->setAliases((array) $this->aliases);
        }

        if ($this instanceof Isolatable) {
            $this->configureIsolation();
        }
    }

    protected function configureIsolation()
    {
        return $this->isolated;
    }

    public function isHidden(): bool
    {
        return $this->hidden;
    }

    public function call($command, array $arguments = [])
    {
        return 0;
    }
}
